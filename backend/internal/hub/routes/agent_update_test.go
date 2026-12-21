package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/version"
	"gorm.io/gorm"
)

const testAgentImage = "ghcr.io/orcacd/agent:latest"

type updatableAgent struct {
	agent  models.Agent
	client *websocket.Client
}

// setupUpdatableAgent creates a connected agent that can be updated to v0.10.0.
func setupUpdatableAgent(t *testing.T, mutate ...func(*models.Agent)) updatableAgent {
	t.Helper()
	setupTestDBWithAgents(t)

	previous := version.Version
	version.Version = "v0.10.0"
	t.Cleanup(func() { version.Version = previous })

	agent := createTestAgentRecord(t, "Updatable", "update-key", models.AgentStatusOnline, nil)
	agent.Version = "v0.9.0"
	agent.ImageRef = testAgentImage
	for _, fn := range mutate {
		fn(&agent)
	}
	if err := db.DB.Model(&models.Agent{}).Where("id = ?", agent.Id).
		Select("Version", "ImageRef", "UpdateBlocker").Updates(&agent).Error; err != nil {
		t.Fatalf("failed to update agent: %v", err)
	}

	client, err := websocket.DefaultHub.Register(agent.Id, nil)
	if err != nil {
		t.Fatalf("register client: %v", err)
	}
	t.Cleanup(client.Close)
	client.SetCapabilities([]string{websocket.CapabilitySelfUpdate})
	return updatableAgent{agent: agent, client: client}
}

func postUpgrade(t *testing.T, id string) *httptest.ResponseRecorder {
	t.Helper()
	router := newAdminRouter()
	router.POST("/api/v1/agents/:id/upgrade", UpgradeAgentHandler)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/agents/"+id+"/upgrade", nil))
	return w
}

func getAgent(t *testing.T, id string) agentResponse {
	t.Helper()
	router := newAdminRouter()
	router.GET("/api/v1/agents/:id", GetAgentHandler)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/agents/"+id, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var body agentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	return body
}

func updateRows(t *testing.T, agentID string) []models.AgentUpdate {
	t.Helper()
	rows, err := gorm.G[models.AgentUpdate](db.DB).Where("agent_id = ?", agentID).Find(t.Context())
	if err != nil {
		t.Fatalf("load agent updates: %v", err)
	}
	return rows
}

func TestUpgradeAgentHandler_StartsTheUpdate(t *testing.T) {
	setup := setupUpdatableAgent(t)

	w := postUpgrade(t, setup.agent.Id)

	if w.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", w.Code, w.Body.String())
	}
	var body agentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if body.Update.State == nil || *body.Update.State != models.AgentUpdateStatePending {
		t.Errorf("update state = %v, want pending", body.Update.State)
	}
	if body.Update.TargetVersion == nil || *body.Update.TargetVersion != "v0.10.0" {
		t.Errorf("update target version = %v, want v0.10.0", body.Update.TargetVersion)
	}

	rows := updateRows(t, setup.agent.Id)
	if len(rows) != 1 || rows[0].FromVersion != "v0.9.0" || rows[0].TargetVersion != "v0.10.0" {
		t.Fatalf("unexpected attempts: %+v", rows)
	}

	select {
	case msg := <-setup.client.Send:
		req := msg.GetAgentUpdateRequest()
		if req == nil || req.RequestId != rows[0].Id || req.TargetVersion != "v0.10.0" {
			t.Fatalf("unexpected message: %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("the agent did not receive the update request")
	}
	assertAuditTargetName(t, "upgrade-requested", "agent", setup.agent.Id, "Updatable")
}

func TestUpgradeAgentHandler_NotFound(t *testing.T) {
	setupTestDBWithAgents(t)

	if w := postUpgrade(t, "missing"); w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestUpgradeAgentHandler_Conflicts(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*models.Agent)
		setup  func(t *testing.T, s updatableAgent)
	}{
		{name: "agent is up to date", mutate: func(a *models.Agent) { a.Version = "v0.10.0" }},
		{name: "agent is newer", mutate: func(a *models.Agent) { a.Version = "v0.11.0" }},
		{name: "image is pinned", mutate: func(a *models.Agent) { a.ImageRef = "ghcr.io/orcacd/agent:0.9.0" }},
		{name: "tag does not cover the hub version", mutate: func(a *models.Agent) { a.ImageRef = "ghcr.io/orcacd/agent:0.9" }},
		{name: "not started with compose", mutate: func(a *models.Agent) { a.UpdateBlocker = models.AgentUpdateBlockerNotCompose }},
		{name: "disabled on the host", mutate: func(a *models.Agent) { a.UpdateBlocker = models.AgentUpdateBlockerDisabled }},
		{name: "agent without the capability", setup: func(t *testing.T, s updatableAgent) { s.client.SetCapabilities(nil) }},
		{name: "agent is offline", setup: func(t *testing.T, s updatableAgent) { s.client.Close() }},
		{
			name: "application is syncing",
			setup: func(t *testing.T, s updatableAgent) {
				repository := createTestRepositoryRecord(t, "Upgrade Repo", "https://github.com/orcacd/upgrade-agent-test")
				createTestApplicationRecord(t, "Syncing App", repository.Id, s.agent.Id)
				if err := db.DB.Model(&models.Application{}).Where("agent_id = ?", s.agent.Id).Update("sync_status", models.Syncing).Error; err != nil {
					t.Fatalf("failed to mark the application as syncing: %v", err)
				}
			},
		},
		{
			name: "update already running",
			setup: func(t *testing.T, s updatableAgent) {
				update := models.AgentUpdate{AgentId: s.agent.Id, State: models.AgentUpdateStatePulling, FromVersion: "v0.9.0", TargetVersion: "v0.10.0"}
				if err := db.DB.Create(&update).Error; err != nil {
					t.Fatalf("failed to create the running update: %v", err)
				}
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mutate []func(*models.Agent)
			if tt.mutate != nil {
				mutate = append(mutate, tt.mutate)
			}
			s := setupUpdatableAgent(t, mutate...)
			if tt.setup != nil {
				tt.setup(t, s)
			}
			before := len(updateRows(t, s.agent.Id))

			w := postUpgrade(t, s.agent.Id)

			if w.Code != http.StatusConflict {
				t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
			}
			if after := len(updateRows(t, s.agent.Id)); after != before {
				t.Errorf("attempts = %d, want %d", after, before)
			}
			select {
			case msg, ok := <-s.client.Send:
				if ok && msg.GetAgentUpdateRequest() != nil {
					t.Error("the agent received an update request")
				}
			default:
			}
		})
	}
}

func TestUpgradeAgentHandler_HubWithoutRelease(t *testing.T) {
	s := setupUpdatableAgent(t)
	version.Version = "dev"

	if w := postUpgrade(t, s.agent.Id); w.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", w.Code, w.Body.String())
	}
}

func TestAgentResponse_UpdateOffer(t *testing.T) {
	tests := []struct {
		name      string
		mutate    func(*models.Agent)
		available *string
		manual    *version.AgentUpdateManualReason
	}{
		{name: "can update", available: new("v0.10.0")},
		{name: "pinned", mutate: func(a *models.Agent) { a.ImageRef = "ghcr.io/orcacd/agent:0.9.0" }, available: new("v0.10.0"), manual: new(version.AgentUpdatePinned)},
		{name: "not compose", mutate: func(a *models.Agent) { a.UpdateBlocker = models.AgentUpdateBlockerNotCompose }, available: new("v0.10.0"), manual: new(version.AgentUpdateNotCompose)},
		{name: "up to date", mutate: func(a *models.Agent) { a.Version = "v0.10.0" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mutate []func(*models.Agent)
			if tt.mutate != nil {
				mutate = append(mutate, tt.mutate)
			}
			s := setupUpdatableAgent(t, mutate...)

			update := getAgent(t, s.agent.Id).Update

			if update.ImageRef == nil || *update.ImageRef != s.agent.ImageRef {
				t.Errorf("image ref = %v, want %q", update.ImageRef, s.agent.ImageRef)
			}
			if !equalPointers(update.AvailableVersion, tt.available) {
				t.Errorf("available version = %v, want %v", deref(update.AvailableVersion), deref(tt.available))
			}
			if !equalPointers(update.ManualReason, tt.manual) {
				t.Errorf("manual reason = %v, want %v", deref(update.ManualReason), deref(tt.manual))
			}
			if update.State != nil || update.StartedAt != nil {
				t.Errorf("an agent without attempts has attempt fields: %+v", update)
			}
		})
	}
}

func TestAgentResponse_UpdateOfferWithoutImageRef(t *testing.T) {
	s := setupUpdatableAgent(t, func(a *models.Agent) { a.ImageRef = "" })

	update := getAgent(t, s.agent.Id).Update

	if update.ImageRef != nil {
		t.Errorf("image ref = %v, want null", *update.ImageRef)
	}
}

func TestAgentResponse_OfflineAgentIsNotTooOld(t *testing.T) {
	s := setupUpdatableAgent(t)
	s.client.Close()

	update := getAgent(t, s.agent.Id).Update

	if update.ManualReason != nil {
		t.Errorf("manual reason = %v, want none: the capabilities of an offline agent are unknown", *update.ManualReason)
	}
}

func TestAgentResponse_LatestAttempt(t *testing.T) {
	s := setupUpdatableAgent(t)
	finished := time.Now().Add(-time.Minute).Truncate(time.Second)
	older := models.AgentUpdate{AgentId: s.agent.Id, State: models.AgentUpdateStateSucceeded, FromVersion: "v0.8.0", TargetVersion: "v0.9.0"}
	latest := models.AgentUpdate{
		AgentId: s.agent.Id, State: models.AgentUpdateStateFailed, FromVersion: "v0.9.0", TargetVersion: "v0.10.0",
		Error: "pull failed", Log: "line 1", FinishedAt: &finished,
	}
	for _, update := range []*models.AgentUpdate{&older, &latest} {
		if err := db.DB.Create(update).Error; err != nil {
			t.Fatalf("failed to create the attempt: %v", err)
		}
		time.Sleep(2 * time.Millisecond)
	}

	update := getAgent(t, s.agent.Id).Update

	if update.State == nil || *update.State != models.AgentUpdateStateFailed {
		t.Fatalf("state = %v, want failed", update.State)
	}
	if deref(update.TargetVersion) != "v0.10.0" || deref(update.Error) != "pull failed" || deref(update.Log) != "line 1" {
		t.Errorf("unexpected attempt: %+v", update)
	}
	if update.StartedAt == nil || update.FinishedAt == nil || *update.FinishedAt != finished.Format(time.RFC3339) {
		t.Errorf("started at %v, finished at %v", deref(update.StartedAt), deref(update.FinishedAt))
	}
}

func TestListAgentsHandler_ReportsTheLatestAttemptOfEachAgent(t *testing.T) {
	s := setupUpdatableAgent(t)
	other := createTestAgentRecord(t, "Other", "other-key", models.AgentStatusOffline, nil)
	for _, agentID := range []string{s.agent.Id, other.Id} {
		for _, state := range []models.AgentUpdateState{models.AgentUpdateStateFailed, models.AgentUpdateStateSucceeded} {
			update := models.AgentUpdate{AgentId: agentID, State: state, FromVersion: "v0.8.0", TargetVersion: "v0.9.0"}
			if err := db.DB.Create(&update).Error; err != nil {
				t.Fatalf("failed to create the attempt: %v", err)
			}
			time.Sleep(2 * time.Millisecond)
		}
	}

	router := newAdminRouter()
	router.GET("/api/v1/agents", ListAgentsHandler)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var agents []agentResponse
	if err := json.Unmarshal(w.Body.Bytes(), &agents); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}

	if len(agents) != 2 {
		t.Fatalf("agents = %d, want 2", len(agents))
	}
	for _, agent := range agents {
		if agent.Update.State == nil || *agent.Update.State != models.AgentUpdateStateSucceeded {
			t.Errorf("agent %s: state = %v, want succeeded", agent.Name, agent.Update.State)
		}
	}
}

func equalPointers[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func deref[T any](p *T) any {
	if p == nil {
		return nil
	}
	return *p
}

package websocket

import (
	"errors"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"gorm.io/gorm"
)

func setupAgentUpdateTestEnv(t *testing.T) {
	t.Helper()
	setupHandlerTestEnv(t)
	// Mirrors the partial unique index of migration 000066.
	if err := db.DB.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_agent_updates_running ON agent_updates(agent_id) WHERE state IN ('pending', 'pulling', 'replacing')`).Error; err != nil {
		t.Fatalf("failed to create the running update index: %v", err)
	}
}

func registerUpdateTestClient(t *testing.T, h *Hub, agentID string, capabilities ...string) *Client {
	t.Helper()
	conn := newTestWSConn(t)
	t.Cleanup(func() { _ = conn.Close() })
	client, err := h.Register(agentID, conn)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	client.SetCapabilities(capabilities)
	return client
}

func createTestUpdate(t *testing.T, agentID string, state models.AgentUpdateState, mutate ...func(*models.AgentUpdate)) *models.AgentUpdate {
	t.Helper()
	update := &models.AgentUpdate{
		AgentId:       agentID,
		State:         state,
		FromVersion:   "v0.9.0",
		TargetVersion: "v0.10.0",
	}
	for _, fn := range mutate {
		fn(update)
	}
	if err := db.DB.Create(update).Error; err != nil {
		t.Fatalf("failed to create agent update: %v", err)
	}
	return update
}

func loadUpdate(t *testing.T, id string) models.AgentUpdate {
	t.Helper()
	update, err := gorm.G[models.AgentUpdate](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("load agent update %s: %v", id, err)
	}
	return update
}

func backdateUpdate(t *testing.T, id string, createdAt time.Time, replacingAt *time.Time) {
	t.Helper()
	err := db.DB.Model(&models.AgentUpdate{}).Where("id = ?", id).
		UpdateColumns(map[string]any{"created_at": createdAt, "replacing_at": replacingAt}).Error
	if err != nil {
		t.Fatalf("backdate agent update: %v", err)
	}
}

func TestStartAgentUpdate_StoresAttemptAndSendsRequest(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	h := NewHub(&log)
	client := registerUpdateTestClient(t, h, agent.Id, CapabilitySelfUpdate)

	update, err := h.StartAgentUpdate(t.Context(), agent.Id, "v0.9.0", "v0.10.0")
	if err != nil {
		t.Fatalf("StartAgentUpdate: %v", err)
	}

	req := receiveServerMessage(t, client).GetAgentUpdateRequest()
	if req == nil {
		t.Fatal("expected an AgentUpdateRequest")
	}
	if req.RequestId != update.Id || req.TargetVersion != "v0.10.0" {
		t.Errorf("unexpected request: %+v", req)
	}

	stored := loadUpdate(t, update.Id)
	if stored.AgentId != agent.Id || stored.State != models.AgentUpdateStatePending ||
		stored.FromVersion != "v0.9.0" || stored.TargetVersion != "v0.10.0" {
		t.Errorf("unexpected attempt: %+v", stored)
	}
}

func TestStartAgentUpdate_OfflineAgent(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	h := NewHub(&log)

	_, err := h.StartAgentUpdate(t.Context(), agent.Id, "v0.9.0", "v0.10.0")
	if !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("expected ErrAgentOffline, got %v", err)
	}
	assertUpdateCount(t, agent.Id, 0)
}

func TestStartAgentUpdate_AgentWithoutCapability(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	h := NewHub(&log)
	registerUpdateTestClient(t, h, agent.Id, CapabilityAgentLogs)

	_, err := h.StartAgentUpdate(t.Context(), agent.Id, "v0.9.0", "v0.10.0")
	if !errors.Is(err, ErrAgentUpdateUnsupported) {
		t.Fatalf("expected ErrAgentUpdateUnsupported, got %v", err)
	}
	assertUpdateCount(t, agent.Id, 0)
}

func TestStartAgentUpdate_OnlyOneRunningUpdate(t *testing.T) {
	for _, state := range []models.AgentUpdateState{models.AgentUpdateStatePending, models.AgentUpdateStatePulling, models.AgentUpdateStateReplacing} {
		t.Run(string(state), func(t *testing.T) {
			setupAgentUpdateTestEnv(t)
			agent := createTestAgent(t, "key-1")
			log := testLogger()
			h := NewHub(&log)
			registerUpdateTestClient(t, h, agent.Id, CapabilitySelfUpdate)
			createTestUpdate(t, agent.Id, state)

			_, err := h.StartAgentUpdate(t.Context(), agent.Id, "v0.9.0", "v0.10.0")
			if !errors.Is(err, ErrAgentUpdateRunning) {
				t.Fatalf("expected ErrAgentUpdateRunning, got %v", err)
			}
			assertUpdateCount(t, agent.Id, 1)
		})
	}
}

func TestStartAgentUpdate_FinishedAttemptsAreKept(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	h := NewHub(&log)
	registerUpdateTestClient(t, h, agent.Id, CapabilitySelfUpdate)
	createTestUpdate(t, agent.Id, models.AgentUpdateStateFailed)
	createTestUpdate(t, agent.Id, models.AgentUpdateStateSucceeded)

	if _, err := h.StartAgentUpdate(t.Context(), agent.Id, "v0.9.0", "v0.10.0"); err != nil {
		t.Fatalf("StartAgentUpdate: %v", err)
	}
	assertUpdateCount(t, agent.Id, 3)
}

func TestStartAgentUpdate_RemovesAttemptThatWasNotSent(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	h := NewHub(&log)
	client := registerUpdateTestClient(t, h, agent.Id, CapabilitySelfUpdate)
	for range cap(client.Send) {
		client.Send <- &messages.ServerMessage{}
	}

	if _, err := h.StartAgentUpdate(t.Context(), agent.Id, "v0.9.0", "v0.10.0"); err == nil {
		t.Fatal("expected an error while the send buffer is full")
	}
	assertUpdateCount(t, agent.Id, 0)
}

func assertUpdateCount(t *testing.T, agentID string, want int64) {
	t.Helper()
	got, err := gorm.G[models.AgentUpdate](db.DB).Where("agent_id = ?", agentID).Count(t.Context(), "*")
	if err != nil {
		t.Fatalf("count agent updates: %v", err)
	}
	if got != want {
		t.Errorf("agent updates = %d, want %d", got, want)
	}
}

func TestHandleAgentUpdateStatus_Progress(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	update := createTestUpdate(t, agent.Id, models.AgentUpdateStatePending)
	client := &Client{Id: agent.Id}

	handleAgentUpdateStatus(t.Context(), client, &messages.AgentUpdateStatus{
		RequestId: update.Id, Phase: messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_PULLING,
	}, &log)
	if got := loadUpdate(t, update.Id); got.State != models.AgentUpdateStatePulling || got.ReplacingAt != nil {
		t.Errorf("after pulling: state %q, replacing_at %v", got.State, got.ReplacingAt)
	}

	handleAgentUpdateStatus(t.Context(), client, &messages.AgentUpdateStatus{
		RequestId: update.Id, Phase: messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_REPLACING,
	}, &log)
	got := loadUpdate(t, update.Id)
	if got.State != models.AgentUpdateStateReplacing || got.ReplacingAt == nil {
		t.Errorf("after replacing: state %q, replacing_at %v", got.State, got.ReplacingAt)
	}
	if got.FinishedAt != nil {
		t.Errorf("a running update must not be finished, got %v", got.FinishedAt)
	}
}

func TestHandleAgentUpdateStatus_ProgressNeverMovesBackwards(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	update := createTestUpdate(t, agent.Id, models.AgentUpdateStateReplacing)

	handleAgentUpdateStatus(t.Context(), &Client{Id: agent.Id}, &messages.AgentUpdateStatus{
		RequestId: update.Id, Phase: messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_PULLING,
	}, &log)

	if got := loadUpdate(t, update.Id); got.State != models.AgentUpdateStateReplacing {
		t.Errorf("state = %q, want replacing", got.State)
	}
}

func TestHandleAgentUpdateStatus_FailureAndRollback(t *testing.T) {
	tests := []struct {
		name  string
		phase messages.AgentUpdatePhase
		from  models.AgentUpdateState
	}{
		{"failed before the swap", messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED, models.AgentUpdateStatePending},
		{"failed while pulling", messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED, models.AgentUpdateStatePulling},
		{"failed while replacing", messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED, models.AgentUpdateStateReplacing},
		{"rolled back", messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_ROLLED_BACK, models.AgentUpdateStateReplacing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupAgentUpdateTestEnv(t)
			agent := createTestAgent(t, "key-1")
			log := testLogger()
			update := createTestUpdate(t, agent.Id, tt.from)

			handleAgentUpdateStatus(t.Context(), &Client{Id: agent.Id}, &messages.AgentUpdateStatus{
				RequestId: update.Id, Phase: tt.phase, ErrorMessage: "image not found", LogTail: "line 1\nline 2",
			}, &log)

			got := loadUpdate(t, update.Id)
			if got.State != models.AgentUpdateStateFailed {
				t.Errorf("state = %q, want failed", got.State)
			}
			if got.Error != "image not found" || got.Log != "line 1\nline 2" {
				t.Errorf("error %q, log %q", got.Error, got.Log)
			}
			if got.FinishedAt == nil {
				t.Error("expected finished_at to be set")
			}
		})
	}
}

func TestHandleAgentUpdateStatus_CompletedWaitsForTheAgentInfo(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	update := createTestUpdate(t, agent.Id, models.AgentUpdateStateReplacing)

	handleAgentUpdateStatus(t.Context(), &Client{Id: agent.Id}, &messages.AgentUpdateStatus{
		RequestId: update.Id, Phase: messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED, LogTail: "done",
	}, &log)

	got := loadUpdate(t, update.Id)
	if got.State != models.AgentUpdateStateReplacing || got.FinishedAt != nil {
		t.Errorf("state %q, finished_at %v: only the reported version may finish the update", got.State, got.FinishedAt)
	}
	if got.Log != "done" {
		t.Errorf("log = %q, want the updater log to be kept", got.Log)
	}
}

func TestHandleAgentUpdateStatus_IgnoresForeignAndFinishedRequests(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	other := createTestAgent(t, "key-2")
	log := testLogger()
	foreign := createTestUpdate(t, other.Id, models.AgentUpdateStatePending)
	finished := createTestUpdate(t, agent.Id, models.AgentUpdateStateFailed, func(u *models.AgentUpdate) { u.Error = "first error" })

	client := &Client{Id: agent.Id}
	handleAgentUpdateStatus(t.Context(), client, &messages.AgentUpdateStatus{
		RequestId: foreign.Id, Phase: messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED, ErrorMessage: "from the wrong agent",
	}, &log)
	handleAgentUpdateStatus(t.Context(), client, &messages.AgentUpdateStatus{
		RequestId: "unknown", Phase: messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED, ErrorMessage: "unknown request",
	}, &log)
	handleAgentUpdateStatus(t.Context(), client, &messages.AgentUpdateStatus{
		RequestId: finished.Id, Phase: messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_REPLACING,
	}, &log)

	if got := loadUpdate(t, foreign.Id); got.State != models.AgentUpdateStatePending || got.Error != "" {
		t.Errorf("an agent changed the update of another agent: %+v", got)
	}
	if got := loadUpdate(t, finished.Id); got.State != models.AgentUpdateStateFailed || got.Error != "first error" {
		t.Errorf("a finished update changed: %+v", got)
	}
}

func TestHandleAgentInfo_SucceedsTheUpdateOnTheTargetVersion(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	update := createTestUpdate(t, agent.Id, models.AgentUpdateStateReplacing)

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: "v0.10.0"}, &log)

	got := loadUpdate(t, update.Id)
	if got.State != models.AgentUpdateStateSucceeded || got.FinishedAt == nil {
		t.Errorf("state %q, finished_at %v", got.State, got.FinishedAt)
	}
}

func TestHandleAgentInfo_SucceedsFromEveryRunningState(t *testing.T) {
	for _, state := range []models.AgentUpdateState{models.AgentUpdateStatePending, models.AgentUpdateStatePulling, models.AgentUpdateStateReplacing} {
		t.Run(string(state), func(t *testing.T) {
			setupAgentUpdateTestEnv(t)
			agent := createTestAgent(t, "key-1")
			log := testLogger()
			update := createTestUpdate(t, agent.Id, state)

			handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: "0.10.0"}, &log)

			if got := loadUpdate(t, update.Id); got.State != models.AgentUpdateStateSucceeded {
				t.Errorf("state = %q, want succeeded", got.State)
			}
		})
	}
}

func TestHandleAgentInfo_OtherVersionsDoNotSucceedTheUpdate(t *testing.T) {
	for _, reported := range []string{"v0.9.0", "v0.10.1", "dev", ""} {
		t.Run(reported, func(t *testing.T) {
			setupAgentUpdateTestEnv(t)
			agent := createTestAgent(t, "key-1")
			log := testLogger()
			update := createTestUpdate(t, agent.Id, models.AgentUpdateStateReplacing)

			handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: reported}, &log)

			if got := loadUpdate(t, update.Id); got.State != models.AgentUpdateStateReplacing {
				t.Errorf("state = %q, want replacing", got.State)
			}
		})
	}
}

func TestHandleAgentInfo_OnlyTheOwnAgentsUpdateSucceeds(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	other := createTestAgent(t, "key-2")
	log := testLogger()
	update := createTestUpdate(t, other.Id, models.AgentUpdateStateReplacing)

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: "v0.10.0"}, &log)

	if got := loadUpdate(t, update.Id); got.State != models.AgentUpdateStateReplacing {
		t.Errorf("state = %q, want replacing", got.State)
	}
}

func TestHandleAgentInfo_LateReconnectSucceedsAnExpiredUpdate(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	update := createTestUpdate(t, agent.Id, models.AgentUpdateStateReplacing)
	backdateUpdate(t, update.Id, time.Now().Add(-time.Hour), nil)
	if _, err := ExpireAgentUpdates(t.Context(), time.Now()); err != nil {
		t.Fatalf("ExpireAgentUpdates: %v", err)
	}
	if got := loadUpdate(t, update.Id); got.State != models.AgentUpdateStateFailed {
		t.Fatalf("setup: state = %q, want failed", got.State)
	}

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: "v0.10.0"}, &log)

	got := loadUpdate(t, update.Id)
	if got.State != models.AgentUpdateStateSucceeded || got.Error != "" {
		t.Errorf("state %q, error %q", got.State, got.Error)
	}
}

func TestHandleAgentInfo_LateReconnectKeepsReportedFailures(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	update := createTestUpdate(t, agent.Id, models.AgentUpdateStateFailed, func(u *models.AgentUpdate) { u.Error = "pull failed" })

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: "v0.10.0"}, &log)

	if got := loadUpdate(t, update.Id); got.State != models.AgentUpdateStateFailed {
		t.Errorf("state = %q, want failed", got.State)
	}
}

func TestHandleAgentInfo_LateReconnectOnlySucceedsTheLatestUpdate(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	expired := createTestUpdate(t, agent.Id, models.AgentUpdateStateReplacing)
	backdateUpdate(t, expired.Id, time.Now().Add(-time.Hour), nil)
	if _, err := ExpireAgentUpdates(t.Context(), time.Now()); err != nil {
		t.Fatalf("ExpireAgentUpdates: %v", err)
	}
	createTestUpdate(t, agent.Id, models.AgentUpdateStateFailed, func(u *models.AgentUpdate) { u.Error = "pull failed" })

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{Version: "v0.10.0"}, &log)

	if got := loadUpdate(t, expired.Id); got.State != models.AgentUpdateStateFailed {
		t.Errorf("state = %q, want failed", got.State)
	}
}

func TestHandleAgentInfo_StoresTheInstallation(t *testing.T) {
	tests := []struct {
		name    string
		blocker messages.AgentUpdateBlocker
		want    models.AgentUpdateBlocker
	}{
		{"none", messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_UNSPECIFIED, models.AgentUpdateBlockerNone},
		{"not in a container", messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_IN_CONTAINER, models.AgentUpdateBlockerNotInContainer},
		{"local image", messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_LOCAL_IMAGE, models.AgentUpdateBlockerLocalImage},
		{"orchestrated", messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_ORCHESTRATED, models.AgentUpdateBlockerOrchestrated},
		{"auto remove", messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_AUTO_REMOVE, models.AgentUpdateBlockerAutoRemove},
		{"disabled", messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED, models.AgentUpdateBlockerDisabled},
		{"not compose", messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE, models.AgentUpdateBlockerNotCompose},
		{"unknown value", messages.AgentUpdateBlocker(99), models.AgentUpdateBlockerNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupAgentUpdateTestEnv(t)
			agent := createTestAgent(t, "key-1")
			log := testLogger()

			handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{
				Version:      "v0.9.0",
				Installation: &messages.AgentInstallation{ImageRef: " ghcr.io/orcacd/agent:latest ", Blocker: tt.blocker},
			}, &log)

			got := loadAgent(t, agent.Id)
			if got.ImageRef != "ghcr.io/orcacd/agent:latest" || got.UpdateBlocker != tt.want {
				t.Errorf("image ref %q, blocker %q", got.ImageRef, got.UpdateBlocker)
			}
		})
	}
}

func TestHandleAgentInfo_ClearsTheInstallationOfAgentsThatDoNotReportIt(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	client := &Client{Id: agent.Id}

	handleAgentInfo(t.Context(), client, &messages.AgentInfo{
		Version:      "v0.9.0",
		Installation: &messages.AgentInstallation{ImageRef: "ghcr.io/orcacd/agent:latest"},
	}, &log)
	handleAgentInfo(t.Context(), client, &messages.AgentInfo{Version: "v0.9.0"}, &log)

	if got := loadAgent(t, agent.Id); got.ImageRef != "" || got.UpdateBlocker != models.AgentUpdateBlockerNone {
		t.Errorf("image ref %q, blocker %q", got.ImageRef, got.UpdateBlocker)
	}
}

func TestHandleAgentInfo_LimitsTheReportedImageRef(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	log := testLogger()
	long := make([]byte, maxReportedImageRefLength*2)
	for i := range long {
		long[i] = 'a'
	}

	handleAgentInfo(t.Context(), &Client{Id: agent.Id}, &messages.AgentInfo{
		Version:      "v0.9.0",
		Installation: &messages.AgentInstallation{ImageRef: string(long)},
	}, &log)

	if got := loadAgent(t, agent.Id); len(got.ImageRef) != maxReportedImageRefLength {
		t.Errorf("image ref length = %d, want %d", len(got.ImageRef), maxReportedImageRefLength)
	}
}

func TestExpireAgentUpdates(t *testing.T) {
	now := time.Now()
	minutesAgo := func(m int) time.Time { return now.Add(-time.Duration(m) * time.Minute) }
	ptr := func(v time.Time) *time.Time { return &v }

	tests := []struct {
		name        string
		state       models.AgentUpdateState
		createdAt   time.Time
		replacingAt *time.Time
		expired     bool
	}{
		{"pending within 15 minutes", models.AgentUpdateStatePending, minutesAgo(14), nil, false},
		{"pending after 15 minutes", models.AgentUpdateStatePending, minutesAgo(16), nil, true},
		{"pulling after 15 minutes", models.AgentUpdateStatePulling, minutesAgo(16), nil, true},
		{"replacing within 5 minutes", models.AgentUpdateStateReplacing, minutesAgo(10), ptr(minutesAgo(4)), false},
		{"replacing after 5 minutes", models.AgentUpdateStateReplacing, minutesAgo(10), ptr(minutesAgo(6)), true},
		{"replacing after 15 minutes", models.AgentUpdateStateReplacing, minutesAgo(16), ptr(minutesAgo(1)), true},
		{"succeeded stays", models.AgentUpdateStateSucceeded, minutesAgo(60), nil, false},
		{"failed stays", models.AgentUpdateStateFailed, minutesAgo(60), nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupAgentUpdateTestEnv(t)
			agent := createTestAgent(t, "key-1")
			update := createTestUpdate(t, agent.Id, tt.state, func(u *models.AgentUpdate) { u.Error = "" })
			backdateUpdate(t, update.Id, tt.createdAt, tt.replacingAt)

			agentIDs, err := ExpireAgentUpdates(t.Context(), now)
			if err != nil {
				t.Fatalf("ExpireAgentUpdates: %v", err)
			}

			got := loadUpdate(t, update.Id)
			if tt.expired {
				if got.State != models.AgentUpdateStateFailed || got.Error == "" || got.FinishedAt == nil {
					t.Errorf("expected an expired update, got state %q, error %q, finished_at %v", got.State, got.Error, got.FinishedAt)
				}
				if len(agentIDs) != 1 || agentIDs[0] != agent.Id {
					t.Errorf("agent IDs = %v, want [%s]", agentIDs, agent.Id)
				}
				return
			}
			if got.State != tt.state || got.Error != "" {
				t.Errorf("update changed: state %q, error %q", got.State, got.Error)
			}
			if len(agentIDs) != 0 {
				t.Errorf("agent IDs = %v, want none", agentIDs)
			}
		})
	}
}

func TestAgentOfflineDelay_ExtendedWhileReplacing(t *testing.T) {
	setupAgentUpdateTestEnv(t)
	agent := createTestAgent(t, "key-1")
	idle := createTestAgent(t, "key-2")
	pulling := createTestAgent(t, "key-3")
	createTestUpdate(t, agent.Id, models.AgentUpdateStateReplacing)
	createTestUpdate(t, pulling.Id, models.AgentUpdateStatePulling)

	if got := agentOfflineDelay(agent.Id); got != agentUpdateOfflineGracePeriod {
		t.Errorf("replacing agent: delay = %v, want %v", got, agentUpdateOfflineGracePeriod)
	}
	if got := agentOfflineDelay(idle.Id); got != agentOfflineGracePeriod {
		t.Errorf("idle agent: delay = %v, want %v", got, agentOfflineGracePeriod)
	}
	if got := agentOfflineDelay(pulling.Id); got != agentOfflineGracePeriod {
		t.Errorf("pulling agent: delay = %v, want %v", got, agentOfflineGracePeriod)
	}
}

func TestPresenceNotifier_UsesTheDelayOfTheAgent(t *testing.T) {
	notifier, clock, _ := newTestPresenceNotifier()
	notifier.delayFor = func(agentId string) time.Duration {
		if agentId == "updating" {
			return agentUpdateOfflineGracePeriod
		}
		return agentOfflineGracePeriod
	}

	notifier.Disconnected("updating")
	notifier.Disconnected("other")

	if len(clock.timers) != 2 {
		t.Fatalf("timers = %d, want 2", len(clock.timers))
	}
	if got := clock.timers[0].delay; got != agentUpdateOfflineGracePeriod {
		t.Errorf("updating agent: delay = %v, want %v", got, agentUpdateOfflineGracePeriod)
	}
	if got := clock.timers[1].delay; got != agentOfflineGracePeriod {
		t.Errorf("other agent: delay = %v, want %v", got, agentOfflineGracePeriod)
	}
}

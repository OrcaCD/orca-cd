package applications

import (
	"errors"
	"slices"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	hubws "github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

func seedImagePullApp(t *testing.T, agentID string) *models.Application {
	t.Helper()
	repo := seedRepo(t)
	app := seedApp(t, repo.Id, agentID, "services: {}\n")
	return &app
}

func TestTriggerImagePull_AgentConnected_SendsRequest(t *testing.T) {
	setupTestDB(t)
	log := zerolog.Nop()
	hub := hubws.NewHub(&log)
	hubws.DefaultHub = hub
	t.Cleanup(func() { hubws.DefaultHub = nil })

	const agentID = "agent-pull-test"
	client, err := hub.Register(agentID, nil)
	if err != nil {
		t.Fatalf("failed to register agent: %v", err)
	}

	app := &models.Application{}
	app.Id = "app-pull-test"
	app.AgentId = agentID
	app.Name = crypto.EncryptedString("my-app")
	app.DeleteOldImages = true

	if !TriggerImagePull(app, SyncOrigin{Source: models.ApplicationEventSourceImageWebhook}) {
		t.Error("expected TriggerImagePull to return true for connected agent")
	}

	select {
	case msg := <-client.Send:
		req := msg.GetPullImagesRequest()
		if req == nil {
			t.Fatalf("expected PullImagesRequest payload, got %T", msg.Payload)
		}
		if req.ApplicationId != app.Id {
			t.Errorf("application_id: got %q, want %q", req.ApplicationId, app.Id)
		}
		if req.ApplicationName != "my-app" {
			t.Errorf("application_name: got %q, want %q", req.ApplicationName, "my-app")
		}
		if req.RequestId == "" {
			t.Error("expected non-empty request_id")
		}
		if !req.DeleteOldImages {
			t.Error("expected delete_old_images=true")
		}

		// The dispatched request ID correlates with a running image_update event.
		event, err := gorm.G[models.ApplicationEvent](db.DB).
			Where("request_id = ?", req.RequestId).First(t.Context())
		if err != nil {
			t.Fatalf("failed to load image update event: %v", err)
		}
		if event.Type != models.ApplicationEventImageUpdate ||
			event.Source != models.ApplicationEventSourceImageWebhook ||
			event.Status != models.ApplicationEventRunning {
			t.Fatalf("unexpected image update event: %+v", event)
		}
	default:
		t.Error("expected a message to be queued on the agent's Send channel")
	}
}

func TestTriggerImagePull_AgentConnected_MarksApplicationSyncing(t *testing.T) {
	setupTestDB(t)
	log := zerolog.Nop()
	hub := hubws.NewHub(&log)
	hubws.DefaultHub = hub
	t.Cleanup(func() { hubws.DefaultHub = nil })

	agent := seedAgent(t)
	app := seedImagePullApp(t, agent.Id)
	if _, err := hub.Register(agent.Id, nil); err != nil {
		t.Fatalf("failed to register agent: %v", err)
	}

	if !TriggerImagePull(app, SyncOrigin{Source: models.ApplicationEventSourceImageWebhook}) {
		t.Fatal("expected TriggerImagePull to return true for connected agent")
	}

	updated, err := gorm.G[models.Application](db.DB).
		Where("id = ?", app.Id).
		First(t.Context())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.SyncStatus != models.Syncing {
		t.Errorf("expected SyncStatus %q, got %q", models.Syncing, updated.SyncStatus)
	}
}

func TestTriggerImagePull_AgentNotConnected_ReturnsFalseAndFailsEvent(t *testing.T) {
	setupTestDB(t)
	log := zerolog.Nop()
	hub := hubws.NewHub(&log)
	hubws.DefaultHub = hub
	t.Cleanup(func() { hubws.DefaultHub = nil })

	agent := seedAgent(t)
	app := seedImagePullApp(t, agent.Id)

	if TriggerImagePull(app, SyncOrigin{Source: models.ApplicationEventSourceGitHubActions}) {
		t.Error("expected TriggerImagePull to return false for disconnected agent")
	}

	events, err := gorm.G[models.ApplicationEvent](db.DB).
		Where("application_id = ?", app.Id).Find(t.Context())
	if err != nil {
		t.Fatalf("failed to load events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	event := events[0]
	if event.Type != models.ApplicationEventImageUpdate ||
		event.Source != models.ApplicationEventSourceGitHubActions ||
		event.Status != models.ApplicationEventFailed ||
		event.ErrorMessage == nil {
		t.Fatalf("expected failed github_actions image event with error, got %+v", event)
	}
}

func TestTriggerImagePull_HubNil_ReturnsFalseAndFailsEvent(t *testing.T) {
	setupTestDB(t)
	hubws.DefaultHub = nil

	agent := seedAgent(t)
	app := seedImagePullApp(t, agent.Id)

	if TriggerImagePull(app, SyncOrigin{Source: models.ApplicationEventSourceImageWebhook}) {
		t.Error("expected TriggerImagePull to return false when hub is nil")
	}

	event, err := gorm.G[models.ApplicationEvent](db.DB).
		Where("application_id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load event: %v", err)
	}
	if event.Status != models.ApplicationEventFailed {
		t.Fatalf("expected failed event when hub is nil, got %+v", event)
	}
}

func TestTriggerImagePull_SendsServices(t *testing.T) {
	setupTestDB(t)
	log := zerolog.Nop()
	hub := hubws.NewHub(&log)
	hubws.DefaultHub = hub
	t.Cleanup(func() { hubws.DefaultHub = nil })

	agent := seedAgent(t)
	app := seedImagePullApp(t, agent.Id)
	app.AutoUpdateDisabledServices = []string{"db"}
	client, err := hub.Register(agent.Id, nil)
	if err != nil {
		t.Fatalf("failed to register agent: %v", err)
	}
	client.SetCapabilities([]string{hubws.CapabilitySelectiveImageUpdates})

	if !TriggerImagePull(app, SyncOrigin{Source: models.ApplicationEventSourceGitHubActions, Services: []string{"db"}}) {
		t.Fatal("expected TriggerImagePull to return true for connected agent")
	}
	req := (<-client.Send).GetPullImagesRequest()
	if req == nil || !slices.Equal(req.Services, []string{"db"}) || !slices.Equal(req.ReleaseAge.GetAutoUpdateDisabledServices(), []string{"db"}) {
		t.Fatalf("expected the services and the services without automatic updates in the request, got %+v", req)
	}
}

// An agent that would update every service gets no pull that names services,
// or of an application with services without automatic updates.
func TestTriggerImagePull_RequiresSelectiveImageUpdates(t *testing.T) {
	setupTestDB(t)
	log := zerolog.Nop()
	hub := hubws.NewHub(&log)
	hubws.DefaultHub = hub
	t.Cleanup(func() { hubws.DefaultHub = nil })

	agent := seedAgent(t)
	app := seedImagePullApp(t, agent.Id)
	client, err := hub.Register(agent.Id, nil)
	if err != nil {
		t.Fatalf("failed to register agent: %v", err)
	}
	client.SetCapabilities([]string{hubws.CapabilityImageCheck})

	if err := CheckImagePull(app, nil); err != nil {
		t.Errorf("expected a pull of every service to work on any agent, got %v", err)
	}
	if err := CheckImagePull(app, []string{"web"}); !errors.Is(err, ErrAgentSelectiveImageUpdatesUnsupported) {
		t.Errorf("expected a pull of services to need the capability, got %v", err)
	}
	app.AutoUpdateDisabledServices = []string{"db"}
	if TriggerImagePull(app, SyncOrigin{Source: models.ApplicationEventSourceImageWebhook}) {
		t.Fatal("expected the pull to be refused")
	}
	select {
	case msg := <-client.Send:
		t.Fatalf("expected no request to the agent, got %T", msg.Payload)
	default:
	}
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("application_id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load image update event: %v", err)
	}
	if event.Status != models.ApplicationEventFailed || event.ErrorMessage == nil || *event.ErrorMessage != ErrAgentSelectiveImageUpdatesUnsupported.Error() {
		t.Errorf("expected a failed event with the upgrade error, got %+v", event)
	}

	// An agent that isn't connected is reported as such by the pull.
	hub.Unregister(agent.Id)
	if err := CheckImagePull(app, []string{"web"}); err != nil {
		t.Errorf("expected no capability error for a disconnected agent, got %v", err)
	}
}

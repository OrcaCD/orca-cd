package applications

import (
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	hubws "github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
)

func awaitImageCheckRequest(t *testing.T, client *hubws.Client) *messages.ImageCheckRequest {
	t.Helper()
	select {
	case msg := <-client.Send:
		req := msg.GetImageCheckRequest()
		if req == nil {
			t.Fatalf("expected ImageCheckRequest, got %T", msg.Payload)
		}
		return req
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for an ImageCheckRequest")
		return nil
	}
}

func TestRequestImageCheck_SendsOneCheckPerInterval(t *testing.T) {
	setupTestDB(t)
	app, client := seedConnectedApp(t)
	client.SetCapabilities([]string{hubws.CapabilityImageCheck})

	if !RequestImageCheck(t.Context(), app) {
		t.Fatal("expected a check to be requested")
	}
	req := awaitImageCheckRequest(t, client)
	if req.ApplicationId != app.Id || req.ApplicationName != app.Name.String() || req.ReleaseAge == nil {
		t.Errorf("unexpected check request %+v", req)
	}

	// The first check is still underway, so the registries aren't queried again.
	if !RequestImageCheck(t.Context(), app) {
		t.Error("expected the requested check to be reported as underway")
	}
	expectNoPullRequest(t, client, 50*time.Millisecond)
}

func TestRequestImageCheck_SkipsAgentsThatCantCheck(t *testing.T) {
	tests := map[string]func(app *models.Application, client *hubws.Client){
		"agent offline": func(app *models.Application, client *hubws.Client) {
			client.SetCapabilities([]string{hubws.CapabilityImageCheck})
			hubws.DefaultHub.Unregister(app.AgentId)
		},
		"older agent": func(_ *models.Application, client *hubws.Client) {
			client.SetCapabilities([]string{hubws.CapabilityContainerMonitoring})
		},
	}
	for name, prepare := range tests {
		t.Run(name, func(t *testing.T) {
			setupTestDB(t)
			app, client := seedConnectedApp(t)
			prepare(app, client)

			if RequestImageCheck(t.Context(), app) {
				t.Error("expected no check")
			}
			expectNoPullRequest(t, client, 50*time.Millisecond)
		})
	}
}

func TestRequestImageCheck_RetriesAfterAFailedSend(t *testing.T) {
	setupTestDB(t)
	app, client := seedConnectedApp(t)
	client.SetCapabilities([]string{hubws.CapabilityImageCheck})

	filled := 0
	for len(client.Send) < cap(client.Send) {
		client.Send <- &messages.ServerMessage{}
		filled++
	}
	if RequestImageCheck(t.Context(), app) {
		t.Fatal("expected no check while the send buffer is full")
	}
	for range filled {
		<-client.Send
	}

	if !RequestImageCheck(t.Context(), app) {
		t.Fatal("expected the dropped check to be requested again")
	}
	awaitImageCheckRequest(t, client)
}

func TestRequestImageCheck_WithoutHub(t *testing.T) {
	hubws.DefaultHub = nil
	if RequestImageCheck(t.Context(), &models.Application{Id: "app-1"}) {
		t.Error("expected no check without a hub")
	}
}

func TestReserveImageCheck_ForgetsExpiredChecks(t *testing.T) {
	t.Cleanup(func() { clear(lastImageChecks) })
	lastImageChecks["expired"] = time.Now().Add(-imageCheckInterval)

	if !reserveImageCheck("app-1") {
		t.Fatal("expected the first check to be reserved")
	}
	if reserveImageCheck("app-1") {
		t.Error("expected a second check within the interval to wait")
	}
	if _, ok := lastImageChecks["expired"]; ok {
		t.Error("expected the expired check to be forgotten")
	}
}

func TestRequestImageCheck_RetriesAfterTheSettingsFailedToLoad(t *testing.T) {
	setupTestDB(t)
	t.Cleanup(func() { clear(lastImageChecks) })
	app, client := seedConnectedApp(t)
	client.SetCapabilities([]string{hubws.CapabilityImageCheck})
	if err := db.DB.Migrator().DropTable(&models.Settings{}); err != nil {
		t.Fatalf("drop settings: %v", err)
	}

	if RequestImageCheck(t.Context(), app) {
		t.Fatal("expected no check without the release age settings")
	}
	expectNoPullRequest(t, client, 50*time.Millisecond)
	if !reserveImageCheck(app.Id) {
		t.Error("expected the failed check to free its slot")
	}
}

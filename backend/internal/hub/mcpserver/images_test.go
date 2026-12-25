package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"gorm.io/gorm"
)

func TestListImageUpdates_ShowsWhyAnUpdateIsHeldBack(t *testing.T) {
	setupTestDB(t)
	useHub(t)
	app := seedApplication(t, "web")
	checkedAt := time.Now().Add(-time.Hour)
	for _, row := range []models.ApplicationImageUpdate{
		{Service: "db", Image: "postgres:18", Status: models.ImageUpdateAvailable},
		{Service: "web", Image: "nginx:1", Status: models.ImageUpdateWaiting, NewVersion: "1.29", Reason: "too new", EligibleAt: new(checkedAt.Add(24 * time.Hour))},
	} {
		row.ApplicationId, row.CheckedAt = app.Id, checkedAt
		if err := db.DB.Create(&row).Error; err != nil {
			t.Fatalf("failed to seed image update: %v", err)
		}
	}
	if err := db.DB.Create(&models.ApplicationImageCheck{ApplicationId: app.Id, CheckedAt: &checkedAt}).Error; err != nil {
		t.Fatalf("failed to seed image check: %v", err)
	}
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("auto_update_disabled_services").
		Updates(t.Context(), models.Application{AutoUpdateDisabledServices: []string{"db"}}); err != nil {
		t.Fatalf("failed to turn off updates: %v", err)
	}

	session := connect(t, testUser(), rbac.Admin())
	var out listImageUpdatesOutput
	if errText := callTool(t, session, "list_image_updates", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("list_image_updates failed: %s", errText)
	}
	if out.CheckedAt == nil || out.CheckRequested || len(out.Images) != 2 {
		t.Fatalf("unexpected output: %+v", out)
	}
	if out.Images[0].Status != "disabled" || out.Images[1].Status != "waiting" || out.Images[1].Reason != "too new" || out.Images[1].EligibleAt == nil {
		t.Errorf("unexpected images: %+v", out.Images)
	}
}

func TestPullImages(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	other := seedApplication(t, "other")
	pulled := make(chan string, 1)
	connectAgent(t, app.AgentId, []string{websocket.CapabilitySelectiveImageUpdates}, func(_ *fakeAgent, msg *messages.ServerMessage) {
		if req := msg.GetPullImagesRequest(); req != nil {
			pulled <- req.GetApplicationId()
		}
	})

	session := connect(t, testUser(), rbac.New([]models.RolePermission{
		grant(models.ResourceApplication, models.ActionPullImages, app.Id),
		grant(models.ResourceApplication, models.ActionRead, other.Id),
	}))
	if errText := callTool(t, session, "pull_images", map[string]any{"applicationId": app.Id}, nil); errText != "" {
		t.Fatalf("pull_images failed: %s", errText)
	}
	select {
	case id := <-pulled:
		if id != app.Id {
			t.Errorf("pulled %q, want %q", id, app.Id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the agent got no pull request")
	}
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("application_id = ?", app.Id).First(t.Context())
	if err != nil || event.Type != models.ApplicationEventImageUpdate || event.ActorName == nil || *event.ActorName != "Test User" {
		t.Errorf("unexpected event: %+v, %v", event, err)
	}

	if errText := callTool(t, session, "pull_images", map[string]any{"applicationId": other.Id}, nil); errText != errApplicationNotFound.Error() {
		t.Errorf("error = %q, want %q", errText, errApplicationNotFound.Error())
	}
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).Update(t.Context(), "rolled_back_at", time.Now()); err != nil {
		t.Fatalf("failed to roll back: %v", err)
	}
	if errText := callTool(t, session, "pull_images", map[string]any{"applicationId": app.Id}, nil); !strings.Contains(errText, "rolled back") {
		t.Errorf("error = %q, want the rollback", errText)
	}
}

func TestPullImages_AgentOffline(t *testing.T) {
	setupTestDB(t)
	useHub(t)
	app := seedApplication(t, "web")

	session := connect(t, testUser(), rbac.Admin())
	if errText := callTool(t, session, "pull_images", map[string]any{"applicationId": app.Id}, nil); errText != errAgentOffline.Error() {
		t.Errorf("error = %q, want %q", errText, errAgentOffline.Error())
	}
}

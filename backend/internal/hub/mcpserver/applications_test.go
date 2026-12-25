package mcpserver

import (
	"slices"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"gorm.io/gorm"
)

func TestListApplications_OnlyReadable(t *testing.T) {
	setupTestDB(t)
	visible := seedApplication(t, "visible")
	seedApplication(t, "hidden")

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRead, visible.Id)}))

	var out listApplicationsOutput
	if errText := callTool(t, session, "list_applications", map[string]any{}, &out); errText != "" {
		t.Fatalf("list_applications failed: %s", errText)
	}
	if len(out.Applications) != 1 || out.Applications[0].Id != visible.Id {
		t.Fatalf("expected only %q, got %+v", visible.Id, out.Applications)
	}
	got := out.Applications[0]
	if got.Name != "visible" || got.AgentName != "agent-visible" || got.RepositoryName != "owner/visible" || got.SyncStatus != string(models.OutOfSync) {
		t.Errorf("unexpected summary: %+v", got)
	}
}

func TestGetApplication_ReturnsComposeAndRecentErrors(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	if err := db.DB.Exec("UPDATE applications SET additional_files = X'01' WHERE id = ?", app.Id).Error; err != nil {
		t.Fatal(err)
	}

	failed := "pull access denied for nginx"
	completed := time.Now()
	event := models.ApplicationEvent{
		ApplicationId: app.Id,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceManual,
		Status:        models.ApplicationEventFailed,
		ErrorMessage:  &failed,
		CompletedAt:   &completed,
	}
	if err := db.DB.Create(&event).Error; err != nil {
		t.Fatalf("failed to seed event: %v", err)
	}

	session := connect(t, testUser(), rbac.Admin())

	var out applicationDetails
	if errText := callTool(t, session, "get_application", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("get_application failed: %s", errText)
	}
	if out.ComposeFile != testComposeFile {
		t.Errorf("composeFile = %q, want %q", out.ComposeFile, testComposeFile)
	}
	if len(out.RecentEvents) != 1 || out.RecentEvents[0].Error != failed || out.RecentEvents[0].Status != string(models.ApplicationEventFailed) {
		t.Errorf("unexpected events: %+v", out.RecentEvents)
	}
}

func TestGetApplication_ReturnsSettings(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("catch_up_pending", "rollback_enabled", "auto_update_disabled_services").
		Updates(t.Context(), models.Application{CatchUpPending: true, RollbackEnabled: true, AutoUpdateDisabledServices: []string{"db"}}); err != nil {
		t.Fatalf("failed to change settings: %v", err)
	}

	session := connect(t, testUser(), rbac.Admin())
	var out applicationDetails
	if errText := callTool(t, session, "get_application", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("get_application failed: %s", errText)
	}
	if !out.CatchUpPending || !out.Settings.RollbackEnabled || !slices.Equal(out.Settings.AutoUpdateDisabledServices, []string{"db"}) {
		t.Errorf("unexpected settings: %+v", out)
	}
}

func TestListApplicationEvents_Paginates(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	other := seedApplication(t, "other")
	start := time.Now().Add(-time.Hour)
	for i, commit := range []string{"first", "second", "third"} {
		event := models.ApplicationEvent{
			CreatedAt:     start.Add(time.Duration(i) * time.Minute),
			ApplicationId: app.Id,
			Type:          models.ApplicationEventDeployment,
			Source:        models.ApplicationEventSourceManual,
			Status:        models.ApplicationEventSucceeded,
			CommitHash:    &commit,
		}
		if err := db.DB.Create(&event).Error; err != nil {
			t.Fatalf("failed to seed event: %v", err)
		}
	}

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRead, app.Id)}))
	tests := []struct {
		args        map[string]any
		wantCommits []string
		wantMore    bool
	}{
		{map[string]any{}, []string{"third", "second", "first"}, false},
		{map[string]any{"limit": 2}, []string{"third", "second"}, true},
		{map[string]any{"limit": 2, "offset": 2}, []string{"first"}, false},
	}
	for _, tt := range tests {
		tt.args["applicationId"] = app.Id
		var out applicationEventsOutput
		if errText := callTool(t, session, "list_application_events", tt.args, &out); errText != "" {
			t.Fatalf("list_application_events(%v) failed: %s", tt.args, errText)
		}
		var commits []string
		for _, event := range out.Events {
			commits = append(commits, event.Commit)
		}
		if !slices.Equal(commits, tt.wantCommits) || out.HasMore != tt.wantMore {
			t.Errorf("list_application_events(%v) = %v, %v, want %v, %v", tt.args, commits, out.HasMore, tt.wantCommits, tt.wantMore)
		}
	}

	for _, args := range []map[string]any{
		{"applicationId": app.Id, "limit": 101},
		{"applicationId": app.Id, "limit": -1},
		{"applicationId": app.Id, "offset": -1},
		{"applicationId": other.Id},
	} {
		if errText := callTool(t, session, "list_application_events", args, nil); errText == "" {
			t.Errorf("list_application_events(%v) succeeded, want an error", args)
		}
	}
}

func TestGetApplication_FiltersRetiredWarnings(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web-warnings")
	const storedWarnings = `[{"code":"floating_image_reference","service":"web"},{"code":"missing_restart_policy","service":"web"}]`
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).Update(t.Context(), "warnings", storedWarnings); err != nil {
		t.Fatalf("failed to seed warnings: %v", err)
	}

	session := connect(t, testUser(), rbac.Admin())

	var out applicationDetails
	if errText := callTool(t, session, "get_application", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("get_application failed: %s", errText)
	}
	if len(out.Warnings) != 1 || out.Warnings[0].Code != "missing_restart_policy" || out.Warnings[0].Service != "web" {
		t.Errorf("unexpected warnings: %+v", out.Warnings)
	}
}

func TestGetApplication_HidesApplicationsWithoutPermission(t *testing.T) {
	setupTestDB(t)
	allowed := seedApplication(t, "allowed")
	other := seedApplication(t, "other")

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRead, allowed.Id)}))

	for _, id := range []string{other.Id, "does-not-exist"} {
		if errText := callTool(t, session, "get_application", map[string]any{"applicationId": id}, nil); errText != errApplicationNotFound.Error() {
			t.Errorf("get_application(%q) error = %q, want %q", id, errText, errApplicationNotFound.Error())
		}
	}
}

func TestListAgents(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")

	session := connect(t, testUser(), rbac.Admin())

	var out listAgentsOutput
	if errText := callTool(t, session, "list_agents", map[string]any{}, &out); errText != "" {
		t.Fatalf("list_agents failed: %s", errText)
	}
	if len(out.Agents) != 1 || out.Agents[0].Id != app.AgentId || out.Agents[0].Status != "online" || out.Agents[0].VersionStatus != "unknown" {
		t.Errorf("unexpected agents: %+v", out.Agents)
	}
}

package mcpserver

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"gorm.io/gorm"
)

func seedDeployment(t *testing.T, applicationID, commit string, status models.ApplicationDeploymentStatus, age time.Duration) models.ApplicationDeployment {
	t.Helper()
	deployment := models.ApplicationDeployment{
		ApplicationId: applicationID,
		Status:        status,
		Commit:        commit,
		ComposeFile:   crypto.EncryptedString(testComposeFile),
		Images:        []models.DeployedImage{{Service: "web", ImageId: "sha256:local"}, {Service: "db", ImageId: "sha256:db", PinnedRef: "postgres@sha256:abc"}},
		DeployedAt:    new(time.Now().Add(-age)),
	}
	if err := db.DB.Create(&deployment).Error; err != nil {
		t.Fatalf("failed to seed deployment: %v", err)
	}
	return deployment
}

func updateApplication(t *testing.T, id, column string, value any) {
	t.Helper()
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", id).Update(t.Context(), column, value); err != nil {
		t.Fatalf("failed to update application: %v", err)
	}
}

func TestListDeployments(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	old := seedDeployment(t, app.Id, "old", models.DeploymentSucceeded, 2*time.Hour)
	current := seedDeployment(t, app.Id, "current", models.DeploymentSucceeded, time.Hour)
	seedDeployment(t, app.Id, "pending", models.DeploymentPending, 0)
	updateApplication(t, app.Id, "current_deployment_id", current.Id)

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRead, app.Id)}))
	var out listDeploymentsOutput
	if errText := callTool(t, session, "list_deployments", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("list_deployments failed: %s", errText)
	}
	if len(out.Deployments) != 2 {
		t.Fatalf("expected the two finished deployments, got %+v", out.Deployments)
	}
	if got := out.Deployments[0]; got.Id != current.Id || !got.Current || got.CanRollBackTo {
		t.Errorf("unexpected current deployment: %+v", got)
	}
	got := out.Deployments[1]
	if got.Id != old.Id || got.Current || !got.CanRollBackTo {
		t.Errorf("unexpected earlier deployment: %+v", got)
	}
	if want := []deployedImage{{"web", "sha256:local"}, {"db", "postgres@sha256:abc"}}; !slices.Equal(got.Images, want) {
		t.Errorf("images = %v, want %v", got.Images, want)
	}
}

func TestRollbackApplication(t *testing.T) {
	setupTestDB(t)
	deployer := useStubDeployer(t)
	app := seedApplication(t, "web")
	other := seedApplication(t, "other")
	old := seedDeployment(t, app.Id, "old", models.DeploymentSucceeded, 2*time.Hour)
	current := seedDeployment(t, app.Id, "current", models.DeploymentSucceeded, time.Hour)
	verifying := seedDeployment(t, app.Id, "verifying", models.DeploymentVerifying, 0)
	foreign := seedDeployment(t, other.Id, "foreign", models.DeploymentSucceeded, time.Hour)
	updateApplication(t, app.Id, "current_deployment_id", current.Id)

	session := connect(t, testUser(), rbac.New([]models.RolePermission{
		grant(models.ResourceApplication, models.ActionRollback, app.Id),
		grant(models.ResourceApplication, models.ActionDeploy, other.Id),
	}))
	rollBack := func(applicationID, deploymentID string) string {
		return callTool(t, session, "rollback_application", map[string]any{"applicationId": applicationID, "deploymentId": deploymentID}, nil)
	}

	for name, tt := range map[string]struct{ application, deployment, want string }{
		"already running":             {app.Id, current.Id, "already runs"},
		"not verified yet":            {app.Id, verifying.Id, "deployment not found"},
		"of another application":      {app.Id, foreign.Id, "deployment not found"},
		"without rollback permission": {other.Id, foreign.Id, errApplicationNotFound.Error()},
	} {
		if errText := rollBack(tt.application, tt.deployment); !strings.Contains(errText, tt.want) {
			t.Errorf("%s: error = %q, want it to contain %q", name, errText, tt.want)
		}
	}
	if len(deployer.rolledBack) != 0 {
		t.Fatalf("unexpected rollbacks: %v", deployer.rolledBack)
	}

	if errText := rollBack(app.Id, old.Id); errText != "" {
		t.Fatalf("rollback_application failed: %s", errText)
	}
	if !slices.Equal(deployer.rolledBack, []string{old.Id}) {
		t.Errorf("rolled back to %v, want %v", deployer.rolledBack, old.Id)
	}
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("application_id = ?", app.Id).First(t.Context())
	if err != nil || event.Type != models.ApplicationEventRollback || event.ActorName == nil || *event.ActorName != "Test User" {
		t.Errorf("unexpected event: %+v, %v", event, err)
	}
	if got := auditEvents(t, app.Id); !slices.Equal(got, []string{"rolled-back"}) {
		t.Errorf("audit events = %v", got)
	}

	updateApplication(t, app.Id, "sync_status", models.Syncing)
	if errText := rollBack(app.Id, old.Id); !strings.Contains(errText, "already in progress") {
		t.Errorf("error = %q, want the running deployment", errText)
	}
	updateApplication(t, app.Id, "sync_status", models.OutOfSync)
	deployer.err = application_deployer.ErrAgentOffline
	if errText := rollBack(app.Id, old.Id); errText != errAgentOffline.Error() {
		t.Errorf("error = %q, want %q", errText, errAgentOffline.Error())
	}
}

// The deployer asks the agent to sync additional files when the application
// has some, even if the target of the rollback has none.
func TestLoadApplication_KeepsFilesForRollback(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	files, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config.yml": []byte("a: 1")})
	if err != nil {
		t.Fatalf("failed to encode files: %v", err)
	}
	updateApplication(t, app.Id, "additional_files", files)

	c := operationCaller()
	loaded, err := c.loadApplication(t.Context(), app.Id, models.ActionRollback)
	if err != nil || loaded.AdditionalFiles == "" {
		t.Errorf("expected the additional files, got %q, %v", loaded.AdditionalFiles, err)
	}
}

func TestResumeAutoSync(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	updateApplication(t, app.Id, "auto_sync_paused", true)

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRollback, app.Id)}))
	for _, want := range []string{"auto-sync resumed", "auto-sync is not paused"} {
		var out startedOutput
		if errText := callTool(t, session, "resume_auto_sync", map[string]any{"applicationId": app.Id}, &out); errText != "" {
			t.Fatalf("resume_auto_sync failed: %s", errText)
		}
		if out.Message != want {
			t.Errorf("message = %q, want %q", out.Message, want)
		}
	}
	stored, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil || stored.AutoSyncPaused {
		t.Errorf("expected auto-sync to be resumed, got %v, %v", stored.AutoSyncPaused, err)
	}
	if got := auditEvents(t, app.Id); !slices.Equal(got, []string{"resumed-auto-sync"}) {
		t.Errorf("audit events = %v", got)
	}
}

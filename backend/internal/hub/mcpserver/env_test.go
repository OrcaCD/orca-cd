package mcpserver

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/envrules"
	"gorm.io/gorm"
)

// envAgent answers with an env file that holds a public variable and a secret.
type envAgent struct {
	mu      sync.Mutex
	updates []*messages.EnvUpdateRequest
}

func (e *envAgent) received() []*messages.EnvUpdateRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.updates)
}

func connectEnvAgent(t *testing.T, app *models.Application, result *messages.EnvUpdateResult) *envAgent {
	t.Helper()
	if _, err := gorm.G[models.Agent](db.DB).Where("id = ?", app.AgentId).Update(t.Context(), "version", "v0.7.0"); err != nil {
		t.Fatalf("failed to set agent version: %v", err)
	}
	agent := &envAgent{}
	connectAgent(t, app.AgentId, nil, func(a *fakeAgent, msg *messages.ServerMessage) {
		if req := msg.GetEnvListRequest(); req != nil {
			a.hub.ResolveEnvListResult(app.AgentId, &messages.EnvListResult{
				RequestId: req.GetRequestId(), ApplicationId: req.GetApplicationId(), Success: true,
				EnvFiles: []*messages.EnvFile{{
					Path: ".env", Services: []string{"web"}, Revision: "rev-1",
					Entries: []*messages.EnvEntry{
						{Key: "LOG_LEVEL", Value: "info"},
						// Agents don't send the value, the hub must not pass it on if one does.
						{Key: "DB_PASSWORD", IsSecret: true, IsSet: true, Value: "old-secret"},
					},
				}},
			})
		}
		if req := msg.GetEnvUpdateRequest(); req != nil {
			agent.mu.Lock()
			agent.updates = append(agent.updates, req)
			agent.mu.Unlock()
			a.hub.ResolveEnvUpdateResult(app.AgentId, &messages.EnvUpdateResult{
				RequestId: req.GetRequestId(), ApplicationId: req.GetApplicationId(),
				Success: result.GetSuccess(), Conflict: result.GetConflict(), ErrorMessage: result.GetErrorMessage(),
			})
		}
	})
	return agent
}

func envPreviewArgs(app *models.Application, changes ...map[string]any) map[string]any {
	return map[string]any{"applicationId": app.Id, "files": []any{map[string]any{"path": ".env", "changes": changes}}}
}

func envEditor(app *models.Application) *rbac.Permissions {
	return rbac.New([]models.RolePermission{
		grant(models.ResourceApplication, models.ActionUpdate, app.Id),
		grant(models.ResourceApplication, models.ActionDeploy, app.Id),
	})
}

func assertNoSecret(t *testing.T, output any) {
	t.Helper()
	raw, err := json.Marshal(output)
	if err != nil {
		t.Fatalf("failed to encode output: %v", err)
	}
	if strings.Contains(string(raw), "-secret") {
		t.Errorf("the output contains a secret: %s", raw)
	}
}

func TestListEnv_HidesSecrets(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	connectEnvAgent(t, &app, nil)

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionRead, app.Id)}))
	var out listEnvOutput
	if errText := callTool(t, session, "list_env", map[string]any{"applicationId": app.Id}, &out); errText != "" {
		t.Fatalf("list_env failed: %s", errText)
	}
	assertNoSecret(t, out)
	if len(out.Files) != 1 || len(out.Files[0].Variables) != 2 {
		t.Fatalf("unexpected files: %+v", out.Files)
	}
	public, secret := out.Files[0].Variables[0], out.Files[0].Variables[1]
	if public.Value == nil || *public.Value != "info" || !public.IsSet || public.IsSecret {
		t.Errorf("unexpected variable: %+v", public)
	}
	if !secret.IsSecret || !secret.IsSet || secret.Value != nil {
		t.Errorf("unexpected secret: %+v", secret)
	}
}

func TestUpdateEnv_AppliesThePreview(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	agent := connectEnvAgent(t, &app, &messages.EnvUpdateResult{Success: true})
	session := connect(t, testUser(), envEditor(&app))

	var preview previewEnvUpdateOutput
	args := envPreviewArgs(&app,
		map[string]any{"key": "LOG_LEVEL", "value": "debug"},
		map[string]any{"key": "DB_PASSWORD", "value": "new-secret"},
		map[string]any{"key": "API_KEY", "value": "api-secret"},
		map[string]any{"key": "REGION", "value": "eu", "isSecret": false},
		map[string]any{"key": "MISSING", "delete": true},
	)
	if errText := callTool(t, session, "preview_env_update", args, &preview); errText != "" {
		t.Fatalf("preview_env_update failed: %s", errText)
	}
	assertNoSecret(t, preview)
	var got []string
	for _, change := range preview.Files[0].Changes {
		got = append(got, fmt.Sprintf("%s %s secret=%v", change.Key, change.Change, change.IsSecret))
	}
	want := []string{
		"LOG_LEVEL modified secret=false", "DB_PASSWORD modified secret=true", "API_KEY added secret=true",
		"REGION added secret=false", "MISSING unchanged secret=true",
	}
	if !slices.Equal(got, want) {
		t.Errorf("changes = %v, want %v", got, want)
	}
	if level := preview.Files[0].Changes[0]; level.OldValue == nil || *level.OldValue != "info" || level.NewValue == nil || *level.NewValue != "debug" {
		t.Errorf("unexpected values: %+v", level)
	}
	if len(agent.received()) != 0 {
		t.Fatal("the preview must not change anything")
	}

	update := map[string]any{"applicationId": app.Id, "previewId": preview.PreviewId}
	var out operationOutput
	if errText := callTool(t, session, "update_env", update, &out); errText != "" {
		t.Fatalf("update_env failed: %s", errText)
	}
	if out.Status != operationSucceeded {
		t.Errorf("unexpected output: %+v", out)
	}
	updates := agent.received()
	if len(updates) != 1 || len(updates[0].Files) != 1 {
		t.Fatalf("unexpected updates: %v", updates)
	}
	file := updates[0].Files[0]
	if file.ExpectedRevision != "rev-1" || len(file.Changes) != 5 || file.Changes[1].Value != "new-secret" || !file.Changes[1].IsSecret || !file.Changes[4].Delete {
		t.Errorf("unexpected file changes: %v", file)
	}
	if got := auditEvents(t, app.Id); !slices.Equal(got, []string{"updated-environment"}) {
		t.Errorf("audit events = %v", got)
	}

	if errText := callTool(t, session, "update_env", update, nil); errText != errEnvPreviewMismatch.Error() {
		t.Errorf("second use: error = %q, want %q", errText, errEnvPreviewMismatch.Error())
	}
}

func TestUpdateEnv_ReportsFailures(t *testing.T) {
	tests := []struct {
		name      string
		result    *messages.EnvUpdateResult
		want      string
		wantAudit []string
	}{
		{"changed file", &messages.EnvUpdateResult{Conflict: true}, "changed since the preview", []string{}},
		{"not saved", &messages.EnvUpdateResult{ErrorMessage: "disk full"}, "disk full", []string{}},
		{"redeploy failed", &messages.EnvUpdateResult{ErrorMessage: envrules.SavedRedeployFailedPrefix + ": port in use"}, "port in use", []string{"updated-environment"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setupTestDB(t)
			app := seedApplication(t, "web")
			connectEnvAgent(t, &app, tt.result)
			session := connect(t, testUser(), envEditor(&app))

			var preview previewEnvUpdateOutput
			if errText := callTool(t, session, "preview_env_update", envPreviewArgs(&app, map[string]any{"key": "A", "value": "1"}), &preview); errText != "" {
				t.Fatalf("preview_env_update failed: %s", errText)
			}
			if errText := callTool(t, session, "update_env", map[string]any{"applicationId": app.Id, "previewId": preview.PreviewId}, nil); !strings.Contains(errText, tt.want) {
				t.Errorf("error = %q, want it to contain %q", errText, tt.want)
			}
			if got := auditEvents(t, app.Id); !slices.Equal(got, tt.wantAudit) {
				t.Errorf("audit events = %v, want %v", got, tt.wantAudit)
			}
		})
	}
}

func TestPreviewEnvUpdate_Rejects(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	connectEnvAgent(t, &app, nil)
	session := connect(t, testUser(), envEditor(&app))

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"unknown file", map[string]any{"applicationId": app.Id, "files": []any{map[string]any{"path": "../.env", "changes": []any{}}}}, "not used by the application"},
		{"no files", map[string]any{"applicationId": app.Id, "files": []any{}}, "no changes"},
		{"no value", envPreviewArgs(&app, map[string]any{"key": "A"}), "needs a value or delete"},
		{"reveals a secret", envPreviewArgs(&app, map[string]any{"key": "DB_PASSWORD", "value": "x", "isSecret": false}), "can't be made visible"},
		{"invalid key", envPreviewArgs(&app, map[string]any{"key": "A=B", "value": "x"}), "may only contain"},
		{"same value", envPreviewArgs(&app, map[string]any{"key": "LOG_LEVEL", "value": "info"}), "nothing to change"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if errText := callTool(t, session, "preview_env_update", tt.args, nil); !strings.Contains(errText, tt.want) {
				t.Errorf("error = %q, want it to contain %q", errText, tt.want)
			}
		})
	}
}

// The tools are listed when the permissions are held for different applications.
func TestEnvUpdate_NeedsBothPermissionsForTheApplication(t *testing.T) {
	setupTestDB(t)
	useHub(t)
	updatable, deployable := seedApplication(t, "web"), seedApplication(t, "other")
	session := connect(t, testUser(), rbac.New([]models.RolePermission{
		grant(models.ResourceApplication, models.ActionUpdate, updatable.Id),
		grant(models.ResourceApplication, models.ActionDeploy, deployable.Id),
	}))

	for _, app := range []models.Application{updatable, deployable} {
		if errText := callTool(t, session, "preview_env_update", envPreviewArgs(&app, map[string]any{"key": "A", "value": "1"}), nil); errText != errApplicationNotFound.Error() {
			t.Errorf("preview_env_update: error = %q, want %q", errText, errApplicationNotFound.Error())
		}
		if errText := callTool(t, session, "update_env", map[string]any{"applicationId": app.Id, "previewId": "x"}, nil); errText != errApplicationNotFound.Error() {
			t.Errorf("update_env: error = %q, want %q", errText, errApplicationNotFound.Error())
		}
	}
}

func TestListEnv_AgentTooOld(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	connectAgent(t, app.AgentId, nil, func(*fakeAgent, *messages.ServerMessage) {
		t.Error("the agent must not be asked")
	})
	session := connect(t, testUser(), rbac.Admin())
	if errText := callTool(t, session, "list_env", map[string]any{"applicationId": app.Id}, nil); !strings.Contains(errText, "too old") {
		t.Errorf("error = %q, want the old agent", errText)
	}
}

func TestEnvPreviewStore(t *testing.T) {
	app := &models.Application{Id: "app", AgentId: "agent", Name: "web"}
	start := time.Now()
	preview := func(age time.Duration) envPreview {
		return envPreview{userID: "user-1", applicationID: "app", agentID: "agent", applicationName: "web", expiresAt: start.Add(previewTTL - age)}
	}
	newStore := func() *envPreviewStore { return &envPreviewStore{byID: map[string]envPreview{}} }

	t.Run("other user or application", func(t *testing.T) {
		store := newStore()
		id := store.add(preview(0))
		if _, ok := store.take(id, "user-2", app); ok {
			t.Error("another user could use the preview")
		}
		if _, ok := store.take(id, "user-1", &models.Application{Id: "other", AgentId: "agent", Name: "web"}); ok {
			t.Error("the preview could be used for another application")
		}
		if _, ok := store.take(id, "user-1", app); !ok {
			t.Error("expected the preview to be still usable by its user")
		}
	})
	t.Run("moved or renamed application", func(t *testing.T) {
		store := newStore()
		for _, changed := range []*models.Application{{Id: "app", AgentId: "other", Name: "web"}, {Id: "app", AgentId: "agent", Name: "renamed"}} {
			if _, ok := store.take(store.add(preview(0)), "user-1", changed); ok {
				t.Errorf("the preview could be used for %+v", changed)
			}
		}
	})
	t.Run("expired", func(t *testing.T) {
		store := newStore()
		if _, ok := store.take(store.add(preview(previewTTL+time.Second)), "user-1", app); ok {
			t.Error("the expired preview could be used")
		}
	})
	t.Run("keeps the newest", func(t *testing.T) {
		store := newStore()
		oldest := store.add(preview(time.Minute))
		var newest string
		for range maxEnvPreviewsPerUser {
			newest = store.add(preview(0))
		}
		if _, ok := store.take(oldest, "user-1", app); ok {
			t.Error("expected the oldest preview to be dropped")
		}
		if _, ok := store.take(newest, "user-1", app); !ok {
			t.Error("expected the newest preview to be kept")
		}
	})
}

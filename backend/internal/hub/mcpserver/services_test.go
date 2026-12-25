package mcpserver

import (
	"slices"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/serviceactions"
	"gorm.io/gorm"
)

func auditEvents(t *testing.T, targetID string) []string {
	t.Helper()
	logs, err := gorm.G[models.AuditLog](db.DB).Where("target_id = ?", targetID).Order("created_at").Find(t.Context())
	if err != nil {
		t.Fatalf("failed to load audit log: %v", err)
	}
	events := make([]string, 0, len(logs))
	for _, log := range logs {
		if log.UserId == nil || *log.UserId != testUser().Id {
			t.Errorf("audit entry %q has the wrong user: %v", log.EventType, log.UserId)
		}
		events = append(events, log.EventType)
	}
	return events
}

func TestRunServiceAction(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	requests := make(chan *messages.ServiceActionRequest, 2)
	connectAgent(t, app.AgentId, []string{serviceactions.Capability}, func(a *fakeAgent, msg *messages.ServerMessage) {
		req := msg.GetServiceActionRequest()
		requests <- req
		result := &messages.ServiceActionResult{RequestId: req.GetRequestId(), ApplicationId: req.GetApplicationId(), Success: true}
		if req.GetAction() == messages.ServiceAction_SERVICE_ACTION_STOP {
			result.Success, result.ErrorMessage = false, "service db has no container"
		}
		a.hub.ResolveServiceActionResult(app.AgentId, result)
	})

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionDeploy, app.Id)}))
	var out operationOutput
	args := map[string]any{"applicationId": app.Id, "action": "restart", "services": []string{"web"}}
	if errText := callTool(t, session, "run_service_action", args, &out); errText != "" {
		t.Fatalf("run_service_action failed: %s", errText)
	}
	if out.Status != operationSucceeded || out.Message != "services restarted" {
		t.Errorf("unexpected output: %+v", out)
	}
	if req := <-requests; req.GetAction() != messages.ServiceAction_SERVICE_ACTION_RESTART || !slices.Equal(req.GetServices(), []string{"web"}) {
		t.Errorf("unexpected request: %v", req)
	}

	if errText := callTool(t, session, "run_service_action", map[string]any{"applicationId": app.Id, "action": "stop"}, nil); errText != "service db has no container" {
		t.Errorf("error = %q, want the one of the agent", errText)
	}
	if got, want := auditEvents(t, app.Id), []string{"restarted-services", "requested-services-stop"}; !slices.Equal(got, want) {
		t.Errorf("audit events = %v, want %v", got, want)
	}
}

func TestRunServiceAction_Rejects(t *testing.T) {
	setupTestDB(t)
	app := seedApplication(t, "web")
	other := seedApplication(t, "other")
	connectAgent(t, app.AgentId, nil, func(*fakeAgent, *messages.ServerMessage) {
		t.Error("the agent must not be asked")
	})
	session := connect(t, testUser(), rbac.New([]models.RolePermission{
		grant(models.ResourceApplication, models.ActionDeploy, app.Id),
		grant(models.ResourceApplication, models.ActionRead, other.Id),
	}))

	tests := []struct {
		name string
		args map[string]any
		want string
	}{
		{"unknown action", map[string]any{"applicationId": app.Id, "action": "kill"}, "start, restart or stop"},
		{"empty services", map[string]any{"applicationId": app.Id, "action": "stop", "services": []string{}}, "services is empty"},
		{"empty service name", map[string]any{"applicationId": app.Id, "action": "stop", "services": []string{""}}, "invalid service name"},
		{"old agent", map[string]any{"applicationId": app.Id, "action": "stop"}, "too old"},
		{"read only", map[string]any{"applicationId": other.Id, "action": "stop"}, errApplicationNotFound.Error()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if errText := callTool(t, session, "run_service_action", tt.args, nil); !strings.Contains(errText, tt.want) {
				t.Errorf("error = %q, want it to contain %q", errText, tt.want)
			}
		})
	}
}

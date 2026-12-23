package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/serviceactions"
	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type serviceActionTestAgent struct {
	mu   sync.Mutex
	reqs []*messages.ServiceActionRequest
}

func (a *serviceActionTestAgent) requests() []*messages.ServiceActionRequest {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.reqs)
}

func withServiceActionAgent(t *testing.T, agentID string, capabilities []string, result *messages.ServiceActionResult) *serviceActionTestAgent {
	t.Helper()
	nop := zerolog.Nop()
	hub := websocket.NewHub(&nop)
	websocket.DefaultHub = hub
	t.Cleanup(func() { websocket.DefaultHub = nil })

	client, err := hub.Register(agentID, nil)
	if err != nil {
		t.Fatalf("failed to register fake agent: %v", err)
	}
	client.SetCapabilities(capabilities)

	agent := &serviceActionTestAgent{}
	go func() {
		for msg := range client.Send {
			if req := msg.GetServiceActionRequest(); req != nil {
				agent.mu.Lock()
				agent.reqs = append(agent.reqs, req)
				agent.mu.Unlock()
				result.RequestId, result.ApplicationId = req.RequestId, req.ApplicationId
				hub.ResolveServiceActionResult(agentID, result)
			}
		}
	}()
	t.Cleanup(client.Close)
	return agent
}

var serviceActionCapabilities = []string{serviceactions.Capability}

func serviceActionRequestTo(t *testing.T, appID, action string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}

	c, w := makeAuthContext(t, "user-1")
	c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/applications/"+appID+"/services/"+action, reader)
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: appID}, {Key: "action", Value: action}}
	RunApplicationServiceActionHandler(c)
	return w
}

func countServiceActionAuditLogs(t *testing.T, eventType, appID string) int64 {
	t.Helper()
	count, err := gorm.G[models.AuditLog](db.DB).
		Where("event_type = ? AND target_type = ? AND target_id = ?", eventType, "application", appID).
		Count(context.Background(), "*")
	if err != nil {
		t.Fatalf("count audit logs: %v", err)
	}
	return count
}

func TestRunApplicationServiceActionHandler_Success(t *testing.T) {
	tests := []struct {
		action     string
		want       messages.ServiceAction
		auditEvent string
	}{
		{"start", messages.ServiceAction_SERVICE_ACTION_START, "started-services"},
		{"restart", messages.ServiceAction_SERVICE_ACTION_RESTART, "restarted-services"},
		{"stop", messages.ServiceAction_SERVICE_ACTION_STOP, "stopped-services"},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			app := setupContainerTest(t)
			agent := withServiceActionAgent(t, app.AgentId, serviceActionCapabilities, &messages.ServiceActionResult{Success: true})

			w := serviceActionRequestTo(t, app.Id, tt.action, map[string]any{"services": []string{"app"}})
			if w.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
			}

			reqs := agent.requests()
			if len(reqs) != 1 || reqs[0].ApplicationId != app.Id || reqs[0].Action != tt.want || !slices.Equal(reqs[0].Services, []string{"app"}) {
				t.Fatalf("unexpected agent requests: %+v", reqs)
			}
			if got := countServiceActionAuditLogs(t, tt.auditEvent, app.Id); got != 1 {
				t.Fatalf("expected one %s audit entry, got %d", tt.auditEvent, got)
			}
		})
	}
}

func TestRunApplicationServiceActionHandler_WithoutBodyTargetsEveryService(t *testing.T) {
	app := setupContainerTest(t)
	agent := withServiceActionAgent(t, app.AgentId, serviceActionCapabilities, &messages.ServiceActionResult{Success: true})

	w := serviceActionRequestTo(t, app.Id, "restart", nil)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if reqs := agent.requests(); len(reqs) != 1 || len(reqs[0].Services) != 0 {
		t.Fatalf("unexpected agent requests: %+v", reqs)
	}
}

func TestRunApplicationServiceActionHandler_Rejects(t *testing.T) {
	tests := []struct {
		name         string
		action       string
		body         any
		capabilities []string
		wantStatus   int
		wantBody     string
	}{
		{name: "empty service name", action: "stop", body: map[string]any{"services": []string{""}},
			capabilities: serviceActionCapabilities, wantStatus: http.StatusBadRequest, wantBody: "invalid service name"},
		{name: "unknown action", action: "pause", capabilities: serviceActionCapabilities, wantStatus: http.StatusBadRequest, wantBody: "path.action"},
		{name: "agent too old", action: "stop", capabilities: monitoringCapabilities, wantStatus: http.StatusUnprocessableEntity, wantBody: "update it"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			app := setupContainerTest(t)
			agent := withServiceActionAgent(t, app.AgentId, tt.capabilities, &messages.ServiceActionResult{Success: true})

			w := serviceActionRequestTo(t, app.Id, tt.action, tt.body)
			if w.Code != tt.wantStatus || !strings.Contains(w.Body.String(), tt.wantBody) {
				t.Fatalf("expected %d with %q, got %d: %s", tt.wantStatus, tt.wantBody, w.Code, w.Body.String())
			}
			if reqs := agent.requests(); len(reqs) != 0 {
				t.Fatalf("expected no agent request, got %+v", reqs)
			}
		})
	}
}

func TestRunApplicationServiceActionHandler_AgentOffline(t *testing.T) {
	app := setupContainerTest(t)
	nop := zerolog.Nop()
	websocket.DefaultHub = websocket.NewHub(&nop)
	t.Cleanup(func() { websocket.DefaultHub = nil })

	w := serviceActionRequestTo(t, app.Id, "start", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d: %s", w.Code, w.Body.String())
	}
}

func TestRunApplicationServiceActionHandler_AgentFailure(t *testing.T) {
	app := setupContainerTest(t)
	withServiceActionAgent(t, app.AgentId, serviceActionCapabilities, &messages.ServiceActionResult{ErrorMessage: "the application has no containers"})

	w := serviceActionRequestTo(t, app.Id, "start", nil)
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "The application has no containers") {
		t.Fatalf("expected 502 with the agent error, got %d: %s", w.Code, w.Body.String())
	}
	if got := countServiceActionAuditLogs(t, "started-services", app.Id); got != 0 {
		t.Fatalf("expected no audit entry for started services, got %d", got)
	}
	if got := countServiceActionAuditLogs(t, "requested-services-start", app.Id); got != 1 {
		t.Fatalf("expected one audit entry for the request, got %d", got)
	}
}

func TestRunApplicationServiceActionHandler_ApplicationNotFound(t *testing.T) {
	app := setupContainerTest(t)
	withServiceActionAgent(t, app.AgentId, serviceActionCapabilities, &messages.ServiceActionResult{Success: true})

	w := serviceActionRequestTo(t, "missing", "start", nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestRunApplicationServiceActionHandler_HubNotInitialized(t *testing.T) {
	app := setupContainerTest(t)
	websocket.DefaultHub = nil

	w := serviceActionRequestTo(t, app.Id, "start", nil)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", w.Code, w.Body.String())
	}
}

func TestRunApplicationServiceActionHandler_AcceptsServicesMissingInTheSyncedComposeFile(t *testing.T) {
	app := setupContainerTest(t)
	agent := withServiceActionAgent(t, app.AgentId, serviceActionCapabilities, &messages.ServiceActionResult{Success: true})

	w := serviceActionRequestTo(t, app.Id, "stop", map[string]any{"services": []string{"still-running"}})
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if reqs := agent.requests(); len(reqs) != 1 || !slices.Equal(reqs[0].Services, []string{"still-running"}) {
		t.Fatalf("unexpected agent requests: %+v", reqs)
	}
}

func TestRunApplicationServiceActionHandler_AuditsAnUnknownOutcome(t *testing.T) {
	origTimeout := serviceActionTimeout
	t.Cleanup(func() { serviceActionTimeout = origTimeout })
	serviceActionTimeout = 50 * time.Millisecond

	app := setupContainerTest(t)
	nop := zerolog.Nop()
	websocket.DefaultHub = websocket.NewHub(&nop)
	t.Cleanup(func() { websocket.DefaultHub = nil })
	client, err := websocket.DefaultHub.Register(app.AgentId, nil)
	if err != nil {
		t.Fatalf("failed to register fake agent: %v", err)
	}
	client.SetCapabilities(serviceActionCapabilities)
	t.Cleanup(client.Close)

	w := serviceActionRequestTo(t, app.Id, "stop", nil)
	if w.Code != http.StatusGatewayTimeout {
		t.Fatalf("expected 504, got %d: %s", w.Code, w.Body.String())
	}
	if got := countServiceActionAuditLogs(t, "requested-services-stop", app.Id); got != 1 {
		t.Fatalf("expected one audit entry for the request, got %d", got)
	}
}

func TestServiceActionTransportError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want int
	}{
		{"agent disconnected", websocket.ErrAgentOffline, http.StatusServiceUnavailable},
		{"agent did not respond", context.DeadlineExceeded, http.StatusGatewayTimeout},
		{"other error", errors.New("send failed"), http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var statusErr huma.StatusError
			if err := serviceActionTransportError(models.Application{}, tt.err); !errors.As(err, &statusErr) || statusErr.GetStatus() != tt.want {
				t.Fatalf("error = %v, want status %d", err, tt.want)
			}
		})
	}
}

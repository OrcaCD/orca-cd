package routes

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func serveNotificationRequest(t *testing.T, method, route, path string, handler gin.HandlerFunc, body any) *httptest.ResponseRecorder {
	t.Helper()

	reqBody, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("failed to marshal request: %v", err)
	}

	router := newAdminRouter()
	router.Handle(method, route, handler)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(w, req)
	return w
}

func storedNotification(t *testing.T, id string) models.Notification {
	t.Helper()

	stored, err := gorm.G[models.Notification](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load notification: %v", err)
	}
	return stored
}

func assertTemplate(t *testing.T, name string, got *crypto.EncryptedString, want string) {
	t.Helper()

	if want == "" {
		if got != nil {
			t.Fatalf("expected no %s template, got %q", name, got.String())
		}
		return
	}
	if got == nil || got.String() != want {
		t.Fatalf("expected %s template %q, got %v", name, want, got)
	}
}

func updateNotificationBody(messageTemplates map[string]any) map[string]any {
	body := map[string]any{
		"enabled":         true,
		"allApplications": true,
		"allAgents":       false,
		"allRepositories": false,
		"events":          []string{string(models.NotificationEventDeploymentFailed)},
	}
	if messageTemplates != nil {
		body["messageTemplates"] = messageTemplates
	}
	return body
}

func TestCreateNotificationHandler_MessageTemplates(t *testing.T) {
	setupTestDBWithNotifications(t)

	w := serveNotificationRequest(t, http.MethodPost, "/api/v1/notifications", "/api/v1/notifications", CreateNotificationHandler, map[string]any{
		"name":            "Templated",
		"type":            "discord",
		"config":          validDiscordConfig,
		"allApplications": true,
		"messageTemplates": map[string]any{
			"applications": "  {{.Message}}{{if .Error}} <@&123>{{end}}\n",
			"agents":       "<!here> {{.Agent}}",
			"repositories": "   ",
		},
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", w.Code, w.Body.String())
	}

	var body notificationResponse
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	want := messageTemplatesResponse{
		Applications: "{{.Message}}{{if .Error}} <@&123>{{end}}",
		Agents:       "<!here> {{.Agent}}",
	}
	if body.MessageTemplates != want {
		t.Fatalf("expected templates %+v, got %+v", want, body.MessageTemplates)
	}

	stored := storedNotification(t, body.Id)
	assertTemplate(t, "application", stored.ApplicationMessageTemplate, want.Applications)
	assertTemplate(t, "agent", stored.AgentMessageTemplate, want.Agents)
	assertTemplate(t, "repository", stored.RepositoryMessageTemplate, "")

	// Templates are stored encrypted, like the name and the config.
	var raw string
	if err := db.DB.Raw("SELECT agent_message_template FROM notifications WHERE id = ?", body.Id).Scan(&raw).Error; err != nil {
		t.Fatalf("failed to read the raw template: %v", err)
	}
	if raw == "" || strings.Contains(raw, "{{.Agent}}") {
		t.Fatalf("expected the template to be stored encrypted, got %q", raw)
	}
}

func TestCreateNotificationHandler_RejectsInvalidMessageTemplate(t *testing.T) {
	tests := map[string]map[string]any{
		"syntax error":  {"applications": "{{.Message"},
		"unknown field": {"agents": "{{.Secret}}"},
		"too long":      {"repositories": strings.Repeat("a", 2001)},
	}

	for name, messageTemplates := range tests {
		t.Run(name, func(t *testing.T) {
			setupTestDBWithNotifications(t)

			w := serveNotificationRequest(t, http.MethodPost, "/api/v1/notifications", "/api/v1/notifications", CreateNotificationHandler, map[string]any{
				"name":             "Broken",
				"type":             "discord",
				"config":           validDiscordConfig,
				"messageTemplates": messageTemplates,
			})
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
			for resource := range messageTemplates {
				if !strings.Contains(w.Body.String(), resource+": invalid message template") {
					t.Fatalf("expected template error naming %s, got %s", resource, w.Body.String())
				}
			}

			count, err := gorm.G[models.Notification](db.DB).Count(t.Context(), "*")
			if err != nil || count != 0 {
				t.Fatalf("expected no notification to be stored, got %d (%v)", count, err)
			}
		})
	}
}

func TestUpdateNotificationHandler_MessageTemplates(t *testing.T) {
	setupTestDBWithNotifications(t)
	notification := createNotificationRecord(t, nil)
	route, path := "/api/v1/notifications/:id", "/api/v1/notifications/"+notification.Id

	w := serveNotificationRequest(t, http.MethodPut, route, path, UpdateNotificationHandler, updateNotificationBody(map[string]any{
		"applications": "<!here> {{.Message}}",
		"agents":       "{{.Agent}} is down",
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	stored := storedNotification(t, notification.Id)
	assertTemplate(t, "application", stored.ApplicationMessageTemplate, "<!here> {{.Message}}")
	assertTemplate(t, "agent", stored.AgentMessageTemplate, "{{.Agent}} is down")

	// Clients that don't know the field keep the templates, and omitted
	// entries keep theirs.
	for _, templates := range []map[string]any{nil, {"repositories": "{{.Repository}}"}} {
		w = serveNotificationRequest(t, http.MethodPut, route, path, UpdateNotificationHandler, updateNotificationBody(templates))
		if w.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
		}
	}
	stored = storedNotification(t, notification.Id)
	assertTemplate(t, "application", stored.ApplicationMessageTemplate, "<!here> {{.Message}}")
	assertTemplate(t, "agent", stored.AgentMessageTemplate, "{{.Agent}} is down")
	assertTemplate(t, "repository", stored.RepositoryMessageTemplate, "{{.Repository}}")

	w = serveNotificationRequest(t, http.MethodPut, route, path, UpdateNotificationHandler, updateNotificationBody(map[string]any{
		"applications": "",
		"agents":       "{{if",
	}))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for an invalid template, got %d: %s", w.Code, w.Body.String())
	}
	// Nothing of a rejected update is applied.
	assertTemplate(t, "application", storedNotification(t, notification.Id).ApplicationMessageTemplate, "<!here> {{.Message}}")

	w = serveNotificationRequest(t, http.MethodPut, route, path, UpdateNotificationHandler, updateNotificationBody(map[string]any{"applications": ""}))
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}
	stored = storedNotification(t, notification.Id)
	assertTemplate(t, "application", stored.ApplicationMessageTemplate, "")
	assertTemplate(t, "agent", stored.AgentMessageTemplate, "{{.Agent}} is down")
}

func TestTestNotificationHandler_RendersMessageTemplate(t *testing.T) {
	setupTestDBWithNotifications(t)
	notification := createNotificationRecord(t, nil)
	if _, err := gorm.G[models.Notification](db.DB).Where("id = ?", notification.Id).Updates(t.Context(), models.Notification{
		ApplicationMessageTemplate: new(crypto.EncryptedString("app: {{.Application}}")),
		AgentMessageTemplate:       new(crypto.EncryptedString("agent: {{.Agent}} {{.Event}}")),
	}); err != nil {
		t.Fatalf("failed to store templates: %v", err)
	}

	var sent string
	sendTestNotification = func(_ models.NotificationType, _, message string) error {
		sent = message
		return nil
	}

	route, path := "/api/v1/notifications/:id/test", "/api/v1/notifications/"+notification.Id+"/test"
	tests := []struct {
		name     string
		body     map[string]any
		wantCode int
		want     string
	}{
		{name: "without a resource sends the default text", body: map[string]any{}, wantCode: http.StatusOK, want: ""},
		{name: "stored application template", body: map[string]any{"resource": "applications"}, wantCode: http.StatusOK, want: "app: example-app"},
		{name: "stored agent template with agent sample data", body: map[string]any{"resource": "agents"}, wantCode: http.StatusOK, want: "agent: example-agent agent.offline"},
		{name: "no repository template sends the default text", body: map[string]any{"resource": "repositories"}, wantCode: http.StatusOK, want: ""},
		{name: "template from the form", body: map[string]any{"resource": "repositories", "messageTemplate": "{{.Repository}}{{if .Error}} <!here>{{end}}"}, wantCode: http.StatusOK, want: "example-repository <!here>"},
		{name: "empty template from the form means default", body: map[string]any{"resource": "applications", "messageTemplate": ""}, wantCode: http.StatusOK, want: ""},
		{name: "custom message wins", body: map[string]any{"message": "ping", "resource": "agents"}, wantCode: http.StatusOK, want: "ping"},
		{name: "invalid template from the form", body: map[string]any{"resource": "agents", "messageTemplate": "{{.Nope}}"}, wantCode: http.StatusBadRequest},
		{name: "invalid resource", body: map[string]any{"resource": "users"}, wantCode: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sent = "unset"
			w := serveNotificationRequest(t, http.MethodPost, route, path, TestNotificationHandler, tt.body)
			if w.Code != tt.wantCode {
				t.Fatalf("expected %d, got %d: %s", tt.wantCode, w.Code, w.Body.String())
			}
			if tt.wantCode == http.StatusOK && sent != tt.want {
				t.Fatalf("expected message %q, got %q", tt.want, sent)
			}
			if tt.wantCode != http.StatusOK && sent != "unset" {
				t.Fatalf("expected nothing to be sent, got %q", sent)
			}
		})
	}
}

func TestValidateMessageTemplateHandler(t *testing.T) {
	setupTestDBWithNotifications(t)
	route := "/api/v1/notifications/validate-template"

	tests := []struct {
		name     string
		body     map[string]any
		wantCode int
		wantErr  string
	}{
		{name: "valid", body: map[string]any{"resource": "applications", "messageTemplate": "{{.Message}}{{if .Error}} <!here>{{end}}"}, wantCode: http.StatusOK},
		{name: "uses the sample data of the resource", body: map[string]any{"resource": "repositories", "messageTemplate": "{{.Repository}}"}, wantCode: http.StatusOK},
		{name: "empty means default", body: map[string]any{"resource": "agents", "messageTemplate": "  "}, wantCode: http.StatusOK},
		{name: "syntax error", body: map[string]any{"resource": "applications", "messageTemplate": "{{.Message"}, wantCode: http.StatusBadRequest, wantErr: "invalid message template"},
		{name: "unknown field", body: map[string]any{"resource": "agents", "messageTemplate": "{{.Secret}}"}, wantCode: http.StatusBadRequest, wantErr: "invalid message template"},
		{name: "renders empty for the resource", body: map[string]any{"resource": "agents", "messageTemplate": "{{.Repository}}"}, wantCode: http.StatusBadRequest, wantErr: "renders an empty message"},
		{name: "missing template", body: map[string]any{"resource": "agents"}, wantCode: http.StatusBadRequest, wantErr: "messageTemplate"},
		{name: "invalid resource", body: map[string]any{"resource": "users", "messageTemplate": "{{.Message}}"}, wantCode: http.StatusBadRequest, wantErr: "body.resource"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := serveNotificationRequest(t, http.MethodPost, route, route, ValidateMessageTemplateHandler, tt.body)
			if w.Code != tt.wantCode {
				t.Fatalf("expected %d, got %d: %s", tt.wantCode, w.Code, w.Body.String())
			}
			if tt.wantErr != "" && !strings.Contains(w.Body.String(), tt.wantErr) {
				t.Fatalf("expected error containing %q, got %s", tt.wantErr, w.Body.String())
			}
		})
	}

	count, err := gorm.G[models.Notification](db.DB).Count(t.Context(), "*")
	if err != nil || count != 0 {
		t.Fatalf("expected nothing to be stored, got %d (%v)", count, err)
	}
}

package mcpserver

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	"gorm.io/gorm"
)

const testNotificationConfig = `{"url":"https://hooks.example.com/secret-token"}`

func seedNotification(t *testing.T, name string, change func(*models.Notification)) models.Notification {
	t.Helper()
	notification := models.Notification{
		Name:                       crypto.EncryptedString(name),
		Enabled:                    true,
		Events:                     []models.NotificationEvent{models.NotificationEventDeploymentFailed},
		Status:                     models.NotificationStatusUnknown,
		Type:                       models.NotificationTypeWebhook,
		Config:                     crypto.EncryptedString(testNotificationConfig),
		ApplicationMessageTemplate: new(crypto.EncryptedString("old {{.Application}}")),
	}
	if change != nil {
		change(&notification)
	}
	if err := db.DB.Create(&notification).Error; err != nil {
		t.Fatalf("failed to seed notification: %v", err)
	}
	return notification
}

func loadStoredNotification(t *testing.T, id string) models.Notification {
	t.Helper()
	stored, err := gorm.G[models.Notification](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load notification: %v", err)
	}
	return stored
}

func TestListNotifications_HidesConfigsAndOthers(t *testing.T) {
	setupTestDB(t)
	visible := seedNotification(t, "visible", nil)
	seedNotification(t, "hidden", nil)

	session := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceNotification, models.ActionRead, visible.Id)}))
	var out listNotificationsOutput
	if errText := callTool(t, session, "list_notifications", map[string]any{}, &out); errText != "" {
		t.Fatalf("list_notifications failed: %s", errText)
	}
	if len(out.Notifications) != 1 || out.Notifications[0].Id != visible.Id {
		t.Fatalf("expected only %q, got %+v", visible.Id, out.Notifications)
	}
	got := out.Notifications[0]
	if got.Type != "webhook" || got.Templates.Applications != "old {{.Application}}" || !slices.Equal(got.Events, []string{"application.deployment.failed"}) {
		t.Errorf("unexpected notification: %+v", got)
	}
	var raw map[string]any
	if errText := callTool(t, session, "list_notifications", map[string]any{}, &raw); errText != "" {
		t.Fatalf("list_notifications failed: %s", errText)
	}
	if encoded, err := json.Marshal(raw); err != nil || strings.Contains(string(encoded), "secret-token") {
		t.Errorf("the config must not be returned: %s, %v", encoded, err)
	}
}

func TestPreviewNotificationTemplate(t *testing.T) {
	setupTestDB(t)
	session := connect(t, testUser(), rbac.Admin())

	var out previewNotificationTemplateOutput
	args := map[string]any{"resource": "repositories", "template": "{{if .Error}}{{.Repository}}: {{.Error}}{{end}}"}
	if errText := callTool(t, session, "preview_notification_template", args, &out); errText != "" {
		t.Fatalf("preview_notification_template failed: %s", errText)
	}
	if len(out.Previews) != 2 || out.Previews[0].Message != "example-repository: example error" || !out.Previews[1].DefaultText {
		t.Errorf("unexpected previews: %+v", out.Previews)
	}

	for want, args := range map[string]map[string]any{
		"does not exist":   {"resource": "agents", "template": "{{.Nope}}"},
		"not supported":    {"resource": "agents", "template": "{{range .Agent}}{{end}}"},
		"invalid resource": {"resource": "users", "template": "x"},
	} {
		if errText := callTool(t, session, "preview_notification_template", args, nil); !strings.Contains(errText, want) {
			t.Errorf("preview %v: error = %q, want it to contain %q", args, errText, want)
		}
	}
}

func TestTestNotification_SendsTheTemplate(t *testing.T) {
	setupTestDB(t)
	notification := seedNotification(t, "chat", nil)
	var sent []string
	var sendErr error
	previous := sendTestNotification
	sendTestNotification = func(_ models.NotificationType, config, message string) error {
		if config != testNotificationConfig {
			t.Errorf("config = %q, want the stored one", config)
		}
		sent = append(sent, message)
		return sendErr
	}
	t.Cleanup(func() { sendTestNotification = previous })

	session := connect(t, testUser(), rbac.Admin())
	stored := map[string]any{"notificationId": notification.Id, "resource": "applications"}
	draft := map[string]any{"notificationId": notification.Id, "resource": "applications", "template": "new {{.Application}}"}
	for _, args := range []map[string]any{stored, draft} {
		if errText := callTool(t, session, "test_notification", args, nil); errText != "" {
			t.Fatalf("test_notification failed: %s", errText)
		}
	}
	if !slices.Equal(sent, []string{"old example-app", "new example-app"}) {
		t.Errorf("sent = %q", sent)
	}
	after := loadStoredNotification(t, notification.Id)
	if after.Status != models.NotificationStatusSuccess || after.ApplicationMessageTemplate.String() != "old {{.Application}}" {
		t.Errorf("expected only the status to change, got %+v", after)
	}

	sendErr = fmt.Errorf("%w: 404 from https://hooks.example.com/[redacted]", notifications.ErrNotificationDispatch)
	if errText := callTool(t, session, "test_notification", stored, nil); !strings.Contains(errText, "404") {
		t.Errorf("error = %q, want the reason", errText)
	}
	if after := loadStoredNotification(t, notification.Id); after.Status != models.NotificationStatusError {
		t.Errorf("status = %q, want error", after.Status)
	}
}

func TestUpdateNotificationTemplates(t *testing.T) {
	setupTestDB(t)
	notification := seedNotification(t, "chat", func(n *models.Notification) {
		n.AgentMessageTemplate = new(crypto.EncryptedString("agent {{.Agent}}"))
		n.RepositoryMessageTemplate = new(crypto.EncryptedString("repo {{.Repository}}"))
	})

	session := connect(t, testUser(), rbac.Admin())
	var out updateNotificationTemplatesOutput
	args := map[string]any{"notificationId": notification.Id, "applications": " new {{.Application}} ", "agents": ""}
	if errText := callTool(t, session, "update_notification_templates", args, &out); errText != "" {
		t.Fatalf("update_notification_templates failed: %s", errText)
	}
	want := updateNotificationTemplatesOutput{
		Previous: notificationTemplates{Applications: "old {{.Application}}", Agents: "agent {{.Agent}}", Repositories: "repo {{.Repository}}"},
		Current:  notificationTemplates{Applications: "new {{.Application}}", Repositories: "repo {{.Repository}}"},
	}
	if out != want {
		t.Errorf("output = %+v, want %+v", out, want)
	}
	stored := loadStoredNotification(t, notification.Id)
	if toNotificationTemplates(&stored) != want.Current || stored.AgentMessageTemplate != nil {
		t.Errorf("stored templates = %+v, want %+v", toNotificationTemplates(&stored), want.Current)
	}
	if !stored.Enabled || stored.Config.String() != testNotificationConfig || len(stored.Events) != 1 {
		t.Errorf("expected the other fields to be kept, got %+v", stored)
	}

	for want, args := range map[string]map[string]any{
		"does not exist": {"notificationId": notification.Id, "applications": "{{.Nope}}"},
		"no template":    {"notificationId": notification.Id},
	} {
		if errText := callTool(t, session, "update_notification_templates", args, nil); !strings.Contains(errText, want) {
			t.Errorf("update %v: error = %q, want it to contain %q", args, errText, want)
		}
	}
}

func TestNotificationTools_CheckPermissions(t *testing.T) {
	setupTestDB(t)
	previous := sendTestNotification
	sendTestNotification = func(models.NotificationType, string, string) error {
		t.Error("nothing must be sent")
		return nil
	}
	t.Cleanup(func() { sendTestNotification = previous })
	readOnly := seedNotification(t, "read-only", nil)
	// It tells about applications the user can't read.
	broad := seedNotification(t, "broad", func(n *models.Notification) { n.AllApplications = true })

	session := connect(t, testUser(), rbac.New([]models.RolePermission{
		grant(models.ResourceNotification, models.ActionRead, readOnly.Id),
		grant(models.ResourceNotification, models.ActionUpdate, broad.Id),
	}))
	for tool, args := range map[string]map[string]any{
		"test_notification":             {"notificationId": readOnly.Id, "resource": "applications"},
		"update_notification_templates": {"notificationId": readOnly.Id, "applications": "new"},
	} {
		if errText := callTool(t, session, tool, args, nil); errText != errNotificationNotFound.Error() {
			t.Errorf("%s error = %q, want %q", tool, errText, errNotificationNotFound.Error())
		}
	}
	args := map[string]any{"notificationId": broad.Id, "applications": "new"}
	if errText := callTool(t, session, "update_notification_templates", args, nil); !strings.Contains(errText, "insufficient permissions") {
		t.Errorf("error = %q, want insufficient permissions", errText)
	}
	if stored := loadStoredNotification(t, broad.Id); stored.ApplicationMessageTemplate.String() != "old {{.Application}}" {
		t.Error("expected the template to be kept")
	}
}

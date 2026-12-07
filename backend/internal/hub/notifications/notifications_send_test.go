package notifications

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications/provider"
	"github.com/OrcaCD/orca-cd/internal/shared/httpclient"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

const testHTTPNotificationType models.NotificationType = "test-http"

type passthroughNotificationProvider struct{}

func (passthroughNotificationProvider) BuildShoutrrrUrls(rawConfig string) ([]string, error) {
	return []string{rawConfig}, nil
}

type capturedNotificationRequest struct {
	Method      string
	ContentType string
	Body        string
}

func newNotificationLogger() *zerolog.Logger {
	var sink bytes.Buffer
	logger := zerolog.New(&sink)
	return &logger
}

func setNotificationConfig(t *testing.T, notificationId, rawConfig string) {
	t.Helper()

	rowsAffected, err := gorm.G[models.Notification](db.DB).
		Where("id = ?", notificationId).
		Update(t.Context(), "config", crypto.EncryptedString(rawConfig))
	if err != nil {
		t.Fatalf("failed to update notification config: %v", err)
	}
	if rowsAffected != 1 {
		t.Fatalf("expected one row to be updated, got %d", rowsAffected)
	}
}

func setHTTPNotificationConfig(t *testing.T, notificationId, rawConfig string) {
	t.Helper()

	rowsAffected, err := gorm.G[models.Notification](db.DB).
		Where("id = ?", notificationId).
		Updates(t.Context(), models.Notification{
			Type:   testHTTPNotificationType,
			Config: crypto.EncryptedString(rawConfig),
		})
	if err != nil {
		t.Fatalf("failed to update notification type and config: %v", err)
	}
	if rowsAffected != 1 {
		t.Fatalf("expected one row to be updated, got %d", rowsAffected)
	}
}

func registerTestHTTPNotificationProvider(t *testing.T) {
	t.Helper()

	provider.Register(testHTTPNotificationType, passthroughNotificationProvider{})
}

func genericNotificationURL(t *testing.T, serverURL string) string {
	t.Helper()

	parsed, err := url.Parse(serverURL)
	if err != nil {
		t.Fatalf("failed to parse test server URL %q: %v", serverURL, err)
	}
	parsed.Scheme = "generic"
	query := parsed.Query()
	query.Set("disabletls", "yes")
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func newNotificationCaptureServer(t *testing.T, statusCode int) (*httptest.Server, <-chan capturedNotificationRequest) {
	t.Helper()

	requests := make(chan capturedNotificationRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("failed to read notification request body: %v", err)
		}

		requests <- capturedNotificationRequest{
			Method:      r.Method,
			ContentType: r.Header.Get("Content-Type"),
			Body:        string(body),
		}

		w.WriteHeader(statusCode)
	}))
	t.Cleanup(server.Close)

	return server, requests
}

func assertCapturedNotificationRequest(t *testing.T, requests <-chan capturedNotificationRequest, wantBody string) {
	t.Helper()

	select {
	case request := <-requests:
		if request.Method != http.MethodPost {
			t.Fatalf("expected notification request method %q, got %q", http.MethodPost, request.Method)
		}
		if !strings.HasPrefix(request.ContentType, "text/plain") {
			t.Fatalf("expected text/plain content type, got %q", request.ContentType)
		}
		if request.Body != wantBody {
			t.Fatalf("expected notification body %q, got %q", wantBody, request.Body)
		}
	default:
		t.Fatal("expected HTTP server to receive notification request")
	}
}

func assertNotificationStatus(t *testing.T, notificationId string, want models.NotificationStatus) {
	t.Helper()

	notification, err := gorm.G[models.Notification](db.DB).Where("id = ?", notificationId).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load notification %s: %v", notificationId, err)
	}
	if notification.Status != want {
		t.Fatalf("expected notification status %q, got %q", want, notification.Status)
	}
}

func TestGetNotificationConfigApplicationNotFound(t *testing.T) {
	setupNotificationsTestDB(t)

	_, err := getNotificationConfig(context.Background(), applicationScope, "missing-application", models.NotificationEventDeploymentFailed)
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expected gorm.ErrRecordNotFound, got %v", err)
	}
}

func TestSendForApplicationIgnoresEmptyMessage(t *testing.T) {
	setupNotificationsTestDB(t)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "empty-message", true, false, models.NotificationStatusUnknown, app.Id)

	SendForApplication(app.Id, models.NotificationEventDeploymentSucceeded, MessageData{Message: "   "}, newNotificationLogger())

	assertNotificationStatus(t, notification.Id, models.NotificationStatusUnknown)
}

func TestSendForApplicationApplicationNotFound(t *testing.T) {
	setupNotificationsTestDB(t)

	notification := seedNotificationRecord(t, "default", true, true, models.NotificationStatusUnknown)

	SendForApplication("missing-application", models.NotificationEventDeploymentSucceeded, MessageData{Message: "ping"}, newNotificationLogger())

	assertNotificationStatus(t, notification.Id, models.NotificationStatusUnknown)
}

func TestSendForApplicationInvalidConfigMarksStatusError(t *testing.T) {
	setupNotificationsTestDB(t)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "invalid-config", true, false, models.NotificationStatusUnknown, app.Id)
	setNotificationConfig(t, notification.Id, `{"webhookId":"123456789"}`)

	SendForApplication(app.Id, models.NotificationEventDeploymentSucceeded, MessageData{Message: "deploy done"}, newNotificationLogger())

	assertNotificationStatus(t, notification.Id, models.NotificationStatusError)
}

func TestSendForApplicationPostsToHTTPWebhook(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "http-webhook", true, false, models.NotificationStatusUnknown, app.Id)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))

	SendForApplication(app.Id, models.NotificationEventDeploymentSucceeded, MessageData{Message: "deploy done"}, newNotificationLogger())

	assertCapturedNotificationRequest(t, requests, "deploy done")
	assertNotificationStatus(t, notification.Id, models.NotificationStatusSuccess)
}

func TestSendForApplicationHTTPWebhookErrorMarksStatusError(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusInternalServerError)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "http-webhook-error", true, false, models.NotificationStatusUnknown, app.Id)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))

	SendForApplication(app.Id, models.NotificationEventDeploymentSucceeded, MessageData{Message: "deploy failed"}, newNotificationLogger())

	assertCapturedNotificationRequest(t, requests, "deploy failed")
	assertNotificationStatus(t, notification.Id, models.NotificationStatusError)
}

func assertNoNotificationRequestReceived(t *testing.T, requests <-chan capturedNotificationRequest) {
	t.Helper()

	select {
	case <-requests:
		t.Fatal("expected no notification request, but the server received one")
	default:
	}
}

func TestSendForApplicationSkipsUnsubscribedEvent(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "failures-only", true, false, models.NotificationStatusUnknown, app.Id)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))
	setNotificationEvents(t, notification.Id, models.NotificationEventDeploymentFailed)

	SendForApplication(app.Id, models.NotificationEventDeploymentSucceeded, MessageData{Message: "deploy done"}, newNotificationLogger())

	assertNoNotificationRequestReceived(t, requests)
	assertNotificationStatus(t, notification.Id, models.NotificationStatusUnknown)
}

func TestSendForAgentPostsToHTTPWebhook(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "agent-webhook", true, false, models.NotificationStatusUnknown)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))
	associateNotification[models.Agent](t, &notification, "Agents", app.AgentId)

	SendForAgent(app.AgentId, models.NotificationEventAgentOffline, MessageData{Message: "agent offline"}, newNotificationLogger())

	assertCapturedNotificationRequest(t, requests, "agent offline")
	assertNotificationStatus(t, notification.Id, models.NotificationStatusSuccess)
}

func TestSendForRepositoryPostsToHTTPWebhook(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "repository-webhook", true, false, models.NotificationStatusUnknown)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))
	if _, err := gorm.G[models.Notification](db.DB).Where("id = ?", notification.Id).Update(t.Context(), "all_repositories", true); err != nil {
		t.Fatalf("failed to set all_repositories: %v", err)
	}

	SendForRepository(app.RepositoryId, models.NotificationEventRepositorySyncFailed, MessageData{Message: "sync failed"}, newNotificationLogger())

	assertCapturedNotificationRequest(t, requests, "sync failed")
	assertNotificationStatus(t, notification.Id, models.NotificationStatusSuccess)
}

func TestSendForAgentDoesNotUseApplicationAssignments(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "applications-only", true, true, models.NotificationStatusUnknown, app.Id)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))

	SendForAgent(app.AgentId, models.NotificationEventAgentOffline, MessageData{Message: "agent offline"}, newNotificationLogger())

	assertNoNotificationRequestReceived(t, requests)
	assertNotificationStatus(t, notification.Id, models.NotificationStatusUnknown)
}

func TestSendForApplicationBlocksSSRFToPrivateIP(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	// Use the real SSRF-protected client instead of the package-wide test
	// override so this test exercises the actual production dial guard.
	previousClient := notificationHTTPClient
	notificationHTTPClient = httpclient.Default
	t.Cleanup(func() {
		notificationHTTPClient = previousClient
	})

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "ssrf-blocked", true, false, models.NotificationStatusUnknown, app.Id)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))

	SendForApplication(app.Id, models.NotificationEventDeploymentSucceeded, MessageData{Message: "deploy done"}, newNotificationLogger())

	assertNoNotificationRequestReceived(t, requests)
	assertNotificationStatus(t, notification.Id, models.NotificationStatusError)
}

func TestSendTestNotificationPostsToHTTPWebhook(t *testing.T) {
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	err := SendTestNotification(testHTTPNotificationType, genericNotificationURL(t, server.URL), "ping")
	if err != nil {
		t.Fatalf("SendTestNotification() error = %v", err)
	}

	assertCapturedNotificationRequest(t, requests, "ping")
}

func TestSendTestNotificationInvalidConfig(t *testing.T) {
	err := SendTestNotification(models.NotificationTypeDiscord, `{"webhookId":"123456789"}`, "ping")
	if !errors.Is(err, ErrInvalidNotificationConfig) {
		t.Fatalf("expected ErrInvalidNotificationConfig, got %v", err)
	}
}

func TestSendTestNotificationRedactsCredentialsFromErrors(t *testing.T) {
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	// The production client blocks the loopback test server, so the send fails
	// with an error that embeds the request URL.
	previousClient := notificationHTTPClient
	notificationHTTPClient = httpclient.Default
	t.Cleanup(func() {
		notificationHTTPClient = previousClient
	})

	target := strings.Replace(genericNotificationURL(t, server.URL), "?", "/secret-token?", 1)
	err := SendTestNotification(testHTTPNotificationType, target, "ping")
	if !errors.Is(err, ErrNotificationDispatch) {
		t.Fatalf("expected ErrNotificationDispatch, got %v", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatalf("expected credentials to be redacted, got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "SSRF detected") {
		t.Fatalf("expected the failure reason to be kept, got %q", err.Error())
	}

	assertNoNotificationRequestReceived(t, requests)
}

func TestSendTestNotificationBlocksSSRFForNonHTTPSchemes(t *testing.T) {
	registerTestHTTPNotificationProvider(t)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })

	accepted := make(chan struct{}, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		_ = conn.Close()
		accepted <- struct{}{}
	}()

	target := "smtp://" + listener.Addr().String() + "/?fromaddress=a@example.com&toaddresses=b@example.com&usestarttls=No"
	err = SendTestNotification(testHTTPNotificationType, target, "ping")
	if !errors.Is(err, ErrNotificationDispatch) {
		t.Fatalf("expected ErrNotificationDispatch, got %v", err)
	}
	if !strings.Contains(err.Error(), "SSRF detected") {
		t.Fatalf("expected SSRF error, got %q", err.Error())
	}

	select {
	case <-accepted:
		t.Fatal("expected no connection to the loopback listener")
	default:
	}
}

func TestRedactError(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "quoted request URL",
			in:   `sending HTTP request: Post "https://hooks.example.com/services/T0/B0/secret?token=abc": no such host`,
			want: `sending HTTP request: Post "https://hooks.example.com/[redacted]": no such host`,
		},
		{
			name: "service URL list",
			in:   "creating sender for URLs [discord://token@123456789?splitlines=no gotify://gotify.example.com/AbCdEf]: invalid",
			want: "creating sender for URLs [discord://123456789/[redacted] gotify://gotify.example.com/[redacted]]: invalid",
		},
		{
			name: "host only",
			in:   "dial https://example.com failed",
			want: "dial https://example.com failed",
		},
		{
			name: "no URL",
			in:   "unexpected response status code: 401 Unauthorized",
			want: "unexpected response status code: 401 Unauthorized",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := redactError(errors.New(tt.in)).Error(); got != tt.want {
				t.Fatalf("redactError() = %q, want %q", got, tt.want)
			}
		})
	}

	if redactError(nil) != nil {
		t.Fatal("expected nil error to stay nil")
	}
}

func TestSetNotificationStatus(t *testing.T) {
	setupNotificationsTestDB(t)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "set-status", true, false, models.NotificationStatusUnknown, app.Id)

	setNotificationStatus(notification.Id, models.NotificationStatusSuccess, newNotificationLogger())

	assertNotificationStatus(t, notification.Id, models.NotificationStatusSuccess)
}

func TestSetNotificationStatusNotificationNotFound(t *testing.T) {
	setupNotificationsTestDB(t)

	notification := seedNotificationRecord(t, "missing-status", true, true, models.NotificationStatusUnknown)

	setNotificationStatus("missing-notification", models.NotificationStatusError, newNotificationLogger())

	assertNotificationStatus(t, notification.Id, models.NotificationStatusUnknown)
}

func setNotificationMessageTemplate(t *testing.T, notificationId, column, messageTemplate string) {
	t.Helper()

	if _, err := gorm.G[models.Notification](db.DB).
		Where("id = ?", notificationId).
		Update(t.Context(), column, crypto.EncryptedString(messageTemplate)); err != nil {
		t.Fatalf("failed to update notification message template: %v", err)
	}
}

func TestSendForApplicationRendersMessageTemplate(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	SetAppURL("https://orca.example.com/")
	t.Cleanup(func() { SetAppURL("") })
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "templated", true, false, models.NotificationStatusUnknown, app.Id)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))
	setNotificationMessageTemplate(t, notification.Id, "application_message_template", `{{.Message}}{{if .Error}} @oncall ({{.Error}}){{end}} {{.Event}} {{.URL}}`)

	SendForApplication(app.Id, models.NotificationEventDeploymentFailed, MessageData{
		Message:     "deploy failed",
		Application: "demo",
		Error:       "exit 1",
	}, newNotificationLogger())

	assertCapturedNotificationRequest(t, requests,
		"deploy failed @oncall (exit 1) application.deployment.failed https://orca.example.com/applications/"+app.Id)
	assertNotificationStatus(t, notification.Id, models.NotificationStatusSuccess)
}

func TestSendForApplicationFallsBackToDefaultTextWhenTemplateFails(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "broken-template", true, false, models.NotificationStatusUnknown, app.Id)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))
	// Stored before validation existed or edited in the database.
	setNotificationMessageTemplate(t, notification.Id, "application_message_template", `{{.Unknown}}`)

	SendForApplication(app.Id, models.NotificationEventDeploymentSucceeded, MessageData{Message: "deploy done"}, newNotificationLogger())

	assertCapturedNotificationRequest(t, requests, "deploy done")
	assertNotificationStatus(t, notification.Id, models.NotificationStatusSuccess)
}

func TestSendForAgentUsesAgentMessageTemplate(t *testing.T) {
	setupNotificationsTestDB(t)
	registerTestHTTPNotificationProvider(t)
	server, requests := newNotificationCaptureServer(t, http.StatusNoContent)

	app := seedNotificationTestApp(t, models.Healthy)
	notification := seedNotificationRecord(t, "agent-template", true, false, models.NotificationStatusUnknown)
	associateNotification[models.Agent](t, &notification, "Agents", app.AgentId)
	setHTTPNotificationConfig(t, notification.Id, genericNotificationURL(t, server.URL))
	setNotificationMessageTemplate(t, notification.Id, "application_message_template", "app template")
	setNotificationMessageTemplate(t, notification.Id, "agent_message_template", "{{.Agent}} {{.Event}}")

	SendForAgent(app.AgentId, models.NotificationEventAgentOffline, MessageData{Message: "agent offline", Agent: "edge"}, newNotificationLogger())

	assertCapturedNotificationRequest(t, requests, "edge agent.offline")
}

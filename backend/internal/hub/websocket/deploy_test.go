package websocket

import (
	"bytes"
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/composewarnings"
	"github.com/rs/zerolog"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupDeployTestEnv(t *testing.T) {
	t.Helper()

	if err := crypto.Init("test-secret-that-is-long-enough-32chars"); err != nil {
		t.Fatalf("failed to init crypto: %v", err)
	}

	dbPath := filepath.Join(t.TempDir(), "test.db")
	testDB, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: gormlogger.New(
			log.New(os.Stderr, "\n", log.LstdFlags),
			gormlogger.Config{LogLevel: gormlogger.Warn, IgnoreRecordNotFoundError: true},
		),
	})
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	if err := testDB.AutoMigrate(&models.Repository{}, &models.Application{}, &models.Notification{}, &models.ApplicationEvent{}, &models.ApplicationDeployment{}, &models.ApplicationHealthChange{}); err != nil {
		t.Fatalf("failed to migrate: %v", err)
	}

	sqlDB, err := testDB.DB()
	if err != nil {
		t.Fatalf("failed to get sql db: %v", err)
	}
	t.Cleanup(func() {
		_ = sqlDB.Close()
		db.DB = nil
	})

	db.DB = testDB
}

// expectAsyncNotification creates an observable completion barrier for the
// fire-and-forget notification goroutine. The invalid provider fails locally
// and sets the notification status after its final database access.
func expectAsyncNotification(t *testing.T) {
	t.Helper()
	t.Cleanup(notificationBarrier(t))
}

func notificationBarrier(t *testing.T) (wait func()) {
	t.Helper()
	notification := models.Notification{
		Name:            crypto.EncryptedString("async notification barrier"),
		Enabled:         true,
		AllApplications: true,
		Events:          models.NotificationEvents,
		Status:          models.NotificationStatusUnknown,
		Type:            models.NotificationType("test-invalid"),
		Config:          crypto.EncryptedString("{}"),
	}
	if err := db.DB.Select("*").Create(&notification).Error; err != nil {
		t.Fatalf("create notification barrier: %v", err)
	}
	return func() {
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			got, err := gorm.G[models.Notification](db.DB).
				Select("status").
				Where("id = ?", notification.Id).
				First(context.Background())
			if err == nil && got.Status == models.NotificationStatusError {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Error("async notification did not finish")
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func seedDeployApp(t *testing.T, syncStatus models.SyncStatus) models.Application {
	t.Helper()
	app := models.Application{
		Name:         crypto.EncryptedString("test-app"),
		AgentId:      "agent-1",
		SyncStatus:   syncStatus,
		HealthStatus: models.UnknownHealth,
		Branch:       "main",
		Path:         "deploy.yml",
		ComposeFile:  crypto.EncryptedString("version: '3.9'\n"),
	}
	if err := db.DB.Select("*").Create(&app).Error; err != nil {
		t.Fatalf("failed to seed application: %v", err)
	}
	return app
}

func TestHandleDeployResult_Success_SetsSynced(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()
	expectAsyncNotification(t)

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{ApplicationId: app.Id, Success: true}, &nop)

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(context.Background())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.SyncStatus != models.Synced {
		t.Errorf("expected SyncStatus %q, got %q", models.Synced, updated.SyncStatus)
	}
	// Health is not assumed on deploy success; it stays unknown until the agent's
	// post-deploy status report arrives.
	if updated.HealthStatus != models.UnknownHealth {
		t.Errorf("expected HealthStatus %q, got %q", models.UnknownHealth, updated.HealthStatus)
	}
	if updated.LastSyncedAt == nil {
		t.Error("expected LastSyncedAt to be set")
	}
	if updated.LastSyncSource == nil || *updated.LastSyncSource != "" {
		t.Errorf("expected empty LastSyncSource for a result without an event, got %v", updated.LastSyncSource)
	}
}

func TestHandleDeployResultPersistsWarningsForMatchingComposeFile(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()
	expectAsyncNotification(t)

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		ApplicationId:     app.Id,
		Success:           true,
		ComposeFileSha256: composewarnings.Hash(app.ComposeFile.String()),
		Warnings: []*messages.ComposeWarning{
			nil,
			{Code: "floating_image_reference", Service: "api"},
			{Code: "missing_restart_policy", Service: "api"},
		},
	}, &nop)

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.Warnings != `[{"code":"missing_restart_policy","service":"api"}]` {
		t.Fatalf("Warnings = %q", updated.Warnings)
	}
}

func TestHandleDeployResultWithoutComposeAnalysisPreservesWarnings(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	const existingWarnings = `[{"code":"privileged_container","service":"api"}]`
	if err := db.DB.Model(&models.Application{}).Where("id = ?", app.Id).
		Update("warnings", existingWarnings).Error; err != nil {
		t.Fatalf("seed application warnings: %v", err)
	}
	nop := zerolog.Nop()
	expectAsyncNotification(t)

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		ApplicationId: app.Id,
		ErrorMessage:  "docker daemon is not ready",
	}, &nop)

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.Warnings != existingWarnings {
		t.Errorf("Warnings = %q, want unchanged %q after failure before analysis", updated.Warnings, existingWarnings)
	}
}

func TestHandleDeployResultDoesNotPersistStaleWarnings(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()
	expectAsyncNotification(t)

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		ApplicationId:     app.Id,
		Success:           true,
		ComposeFileSha256: composewarnings.Hash("a newer compose file"),
		Warnings:          []*messages.ComposeWarning{{Code: "invalid_compose"}},
	}, &nop)

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.Warnings != "[]" {
		t.Fatalf("stale warnings were persisted: %q", updated.Warnings)
	}
}

func TestHandleDeployResultLogsComposeWarningsPersistenceError(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	if err := db.DB.Exec(`CREATE TRIGGER fail_compose_warning_update
		BEFORE UPDATE OF warnings ON applications
		BEGIN
			SELECT RAISE(FAIL, 'warning persistence failed');
		END`).Error; err != nil {
		t.Fatalf("create warning failure trigger: %v", err)
	}

	// handleDeployResult hands the logger to an async notification goroutine,
	// so the buffer must be safe for concurrent use.
	var logOutput lockedBuffer
	logger := zerolog.New(&logOutput)
	expectAsyncNotification(t)

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		ApplicationId:     app.Id,
		Success:           true,
		ComposeFileSha256: composewarnings.Hash(app.ComposeFile.String()),
		Warnings:          []*messages.ComposeWarning{{Code: "invalid_compose"}},
	}, &logger)

	if !strings.Contains(logOutput.String(), "failed to store compose warnings") {
		t.Fatalf("expected warning persistence error to be logged, got %q", logOutput.String())
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.SyncStatus != models.Synced {
		t.Errorf("SyncStatus = %q, want %q after warning persistence failure", updated.SyncStatus, models.Synced)
	}
	if updated.Warnings != "[]" {
		t.Errorf("Warnings = %q, want unchanged warnings after persistence failure", updated.Warnings)
	}
}

func TestStoreComposeWarnings_ComposeFileChangedDuringDeployLogsAndSkipsUpdate(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	// app still holds the compose file the agent deployed; the stored one is newer.
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("ComposeFile").
		Updates(t.Context(), models.Application{ComposeFile: crypto.EncryptedString("newer compose file")}); err != nil {
		t.Fatalf("update application compose file: %v", err)
	}

	var logOutput bytes.Buffer
	logger := zerolog.New(&logOutput)
	err := storeComposeWarnings(t.Context(), app.AgentId, &app, &messages.DeployResult{
		ApplicationId:     app.Id,
		ComposeFileSha256: composewarnings.Hash(app.ComposeFile.String()),
		Warnings:          []*messages.ComposeWarning{{Code: "invalid_compose"}},
	}, &logger)
	if err != nil {
		t.Fatalf("storeComposeWarnings() error = %v", err)
	}
	if !strings.Contains(logOutput.String(), "compose warnings are stale; application compose file changed") {
		t.Fatalf("expected stale warning log, got %q", logOutput.String())
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.Warnings != "[]" {
		t.Errorf("Warnings = %q, want unchanged warnings for stale result", updated.Warnings)
	}
}

func TestHandleDeployResultCompletesMatchingEvent(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	requestID := "deploy-request"
	if _, err := applicationevents.Start(t.Context(), applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceManual,
	}); err != nil {
		t.Fatalf("start event: %v", err)
	}
	nop := zerolog.Nop()
	expectAsyncNotification(t)
	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{RequestId: requestID, ApplicationId: app.Id, Success: true}, &nop)
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("request_id = ?", requestID).First(t.Context())
	if err != nil || event.Status != models.ApplicationEventSucceeded {
		t.Fatalf("event=%+v err=%v", event, err)
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.LastSyncSource == nil || *updated.LastSyncSource != models.ApplicationEventSourceManual {
		t.Errorf("expected LastSyncSource %q, got %v", models.ApplicationEventSourceManual, updated.LastSyncSource)
	}
}

func TestHandleDeployResultDoesNotCompleteMismatchedEvent(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	requestID := "expected-request"
	if _, err := applicationevents.Start(t.Context(), applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceManual,
	}); err != nil {
		t.Fatalf("start event: %v", err)
	}
	nop := zerolog.Nop()
	expectAsyncNotification(t)
	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{RequestId: "other-request", ApplicationId: app.Id, Success: true}, &nop)
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("request_id = ?", requestID).First(t.Context())
	if err != nil || event.Status != models.ApplicationEventRunning {
		t.Fatalf("event=%+v err=%v", event, err)
	}
}

func TestFailRunningDeploymentEventsForAgent(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedAppForAgent(t, "agent-1")
	other := seedAppForAgent(t, "agent-2")
	tests := []struct {
		requestID     string
		applicationID string
		eventType     models.ApplicationEventType
		want          models.ApplicationEventStatus
	}{
		{"deployment", app.Id, models.ApplicationEventDeployment, models.ApplicationEventFailed},
		{"commit-sync", app.Id, models.ApplicationEventCommitSync, models.ApplicationEventRunning},
		{"image-update", app.Id, models.ApplicationEventImageUpdate, models.ApplicationEventRunning},
		{"rollback", app.Id, models.ApplicationEventRollback, models.ApplicationEventFailed},
		{"other-agent", other.Id, models.ApplicationEventDeployment, models.ApplicationEventRunning},
	}
	for _, test := range tests {
		requestID := test.requestID
		if _, err := applicationevents.Start(t.Context(), applicationevents.Params{
			ApplicationID: test.applicationID,
			RequestID:     &requestID,
			Type:          test.eventType,
			Source:        models.ApplicationEventSourceManual,
		}); err != nil {
			t.Fatalf("start %s event: %v", test.requestID, err)
		}
	}

	nop := zerolog.Nop()
	expectAsyncNotification(t)
	failRunningDeploymentEventsForAgent(t.Context(), "agent-1", &nop)

	for _, test := range tests {
		event, err := gorm.G[models.ApplicationEvent](db.DB).
			Where("request_id = ?", test.requestID).
			First(t.Context())
		if err != nil {
			t.Fatalf("load %s event: %v", test.requestID, err)
		}
		if event.Status != test.want {
			t.Errorf("%s status = %q, want %q", test.requestID, event.Status, test.want)
		}
	}
}

func TestHandleDeployResult_Failure_SetsOutOfSync(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()
	expectAsyncNotification(t)

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		ApplicationId: app.Id,
		Success:       false,
		ErrorMessage:  "boom",
	}, &nop)

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(context.Background())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.SyncStatus != models.OutOfSync {
		t.Errorf("expected SyncStatus %q, got %q", models.OutOfSync, updated.SyncStatus)
	}
	if updated.HealthStatus != models.UnknownHealth {
		t.Errorf("expected HealthStatus to stay %q, got %q", models.UnknownHealth, updated.HealthStatus)
	}
	if updated.LastSyncedAt != nil {
		t.Error("expected LastSyncedAt to remain nil on failure")
	}
}

func TestUpdateApplicationStatus_AppliesUpdate(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.UnknownSync)
	nop := zerolog.Nop()

	err := updateApplicationStatus(context.Background(), app.AgentId, app.Id, models.Application{
		SyncStatus: models.Synced,
	}, nil, &nop)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(context.Background())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.SyncStatus != models.Synced {
		t.Errorf("expected SyncStatus %q, got %q", models.Synced, updated.SyncStatus)
	}
}

func TestUpdateApplicationStatus_UnknownApp_NoError(t *testing.T) {
	setupDeployTestEnv(t)
	nop := zerolog.Nop()

	// Updating a non-existent id affects zero rows but is not an error.
	err := updateApplicationStatus(context.Background(), "agent-1", "does-not-exist", models.Application{
		SyncStatus: models.Synced,
	}, nil, &nop)
	if err != nil {
		t.Fatalf("expected no error for unknown app, got %v", err)
	}
}

func TestUpdateApplicationStatus_ReturnsDatabaseError(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.UnknownSync)
	if err := db.DB.Exec(`CREATE TRIGGER fail_application_status_update
		BEFORE UPDATE OF sync_status ON applications
		BEGIN
			SELECT RAISE(FAIL, 'status update failed');
		END`).Error; err != nil {
		t.Fatalf("create status failure trigger: %v", err)
	}

	nop := zerolog.Nop()
	err := updateApplicationStatus(t.Context(), app.AgentId, app.Id, models.Application{
		SyncStatus: models.Synced,
	}, nil, &nop)
	if err == nil || !strings.Contains(err.Error(), "status update failed") {
		t.Fatalf("updateApplicationStatus() error = %v, want status update failure", err)
	}
}

func TestHandleDeployResult_OtherAgentsApplicationIsIgnored(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	requestID := "foreign-request"
	if _, err := applicationevents.Start(t.Context(), applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceManual,
	}); err != nil {
		t.Fatalf("start event: %v", err)
	}
	nop := zerolog.Nop()

	for _, success := range []bool{true, false} {
		handleDeployResult(t.Context(), "agent-2", &messages.DeployResult{RequestId: requestID, ApplicationId: app.Id, Success: success, ErrorMessage: "boom"}, &nop)
	}

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.SyncStatus != models.Syncing {
		t.Errorf("expected SyncStatus %q, got %q", models.Syncing, updated.SyncStatus)
	}
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("request_id = ?", requestID).First(t.Context())
	if err != nil || event.Status != models.ApplicationEventRunning {
		t.Fatalf("event=%+v err=%v", event, err)
	}
}

func TestHandleDeployResult_RecordsDeployment(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()
	expectAsyncNotification(t)
	if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-1"); err != nil {
		t.Fatalf("start deployment: %v", err)
	}

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		RequestId:     "req-1",
		ApplicationId: app.Id,
		Success:       true,
		Images:        []*messages.ServiceImage{{Service: "web", ImageId: "sha256:web", PinnedRef: "nginx@sha256:web"}},
	}, &nop)

	recorded, err := gorm.G[models.ApplicationDeployment](db.DB).Where("application_id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load deployment: %v", err)
	}
	if recorded.Status != models.DeploymentSucceeded {
		t.Errorf("deployment status = %q, want succeeded", recorded.Status)
	}
	if len(recorded.Images) != 1 || recorded.Images[0].PinnedRef != "nginx@sha256:web" {
		t.Errorf("deployment images = %v", recorded.Images)
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.CurrentDeploymentId == nil || *updated.CurrentDeploymentId != recorded.Id {
		t.Errorf("current deployment = %v, want %q", updated.CurrentDeploymentId, recorded.Id)
	}
}

// A result whose event can't be loaded must still complete the deployment
// instead of leaving the application syncing.
func TestHandleDeployResult_EventLookupFailureStillAppliesResult(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()
	expectAsyncNotification(t)
	if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-1"); err != nil {
		t.Fatalf("start deployment: %v", err)
	}
	if err := db.DB.Migrator().DropTable(&models.ApplicationEvent{}); err != nil {
		t.Fatalf("drop events table: %v", err)
	}

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		RequestId:     "req-1",
		ApplicationId: app.Id,
		Success:       true,
	}, &nop)

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.SyncStatus != models.Synced {
		t.Errorf("expected SyncStatus %q, got %q", models.Synced, updated.SyncStatus)
	}
	recorded, err := gorm.G[models.ApplicationDeployment](db.DB).Where("application_id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load deployment: %v", err)
	}
	if recorded.Status != models.DeploymentSucceeded {
		t.Errorf("deployment status = %q, want succeeded", recorded.Status)
	}
}

func TestHandleDeployResult_FailureDiscardsDeployment(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()
	expectAsyncNotification(t)
	if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-1"); err != nil {
		t.Fatalf("start deployment: %v", err)
	}

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		RequestId:     "req-1",
		ApplicationId: app.Id,
		ErrorMessage:  "compose up failed",
	}, &nop)

	count, err := gorm.G[models.ApplicationDeployment](db.DB).Where("application_id = ?", app.Id).Count(t.Context(), "*")
	if err != nil {
		t.Fatalf("count deployments: %v", err)
	}
	if count != 0 {
		t.Errorf("expected the failed deployment to be discarded, got %d", count)
	}
}

func TestHandleDeployResult_ClearsCatchUpPendingOnSuccessAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name    string
		success bool
	}{
		{name: "success", success: true},
		{name: "failure", success: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupDeployTestEnv(t)
			app := seedDeployApp(t, models.Syncing)
			if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
				Update(t.Context(), "catch_up_pending", true); err != nil {
				t.Fatalf("set catch_up_pending: %v", err)
			}
			if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-1"); err != nil {
				t.Fatalf("start deployment: %v", err)
			}
			nop := zerolog.Nop()
			expectAsyncNotification(t)

			handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
				RequestId:     "req-1",
				ApplicationId: app.Id,
				Success:       tc.success,
				ErrorMessage:  "compose failed",
			}, &nop)

			updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
			if err != nil {
				t.Fatalf("load application: %v", err)
			}
			if updated.CatchUpPending {
				t.Errorf("expected CatchUpPending=false after deploy %s", tc.name)
			}
		})
	}
}

func TestHandleDeployResult_PreservesCatchUpPendingWhenNewerDeploymentPending(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Update(t.Context(), "catch_up_pending", true); err != nil {
		t.Fatalf("set catch_up_pending: %v", err)
	}
	// A newer deployment superseded req-old.
	if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-new"); err != nil {
		t.Fatalf("start newer deployment: %v", err)
	}
	nop := zerolog.Nop()
	expectAsyncNotification(t)

	handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		RequestId:     "req-old",
		ApplicationId: app.Id,
		Success:       true,
	}, &nop)

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if !updated.CatchUpPending {
		t.Error("expected CatchUpPending to stay true while a newer deployment is still pending")
	}
}

func TestHandleDeployResult_ReturnsTrackedStatus(t *testing.T) {
	setupDeployTestEnv(t)
	app := seedDeployApp(t, models.Syncing)
	nop := zerolog.Nop()

	// Unowned agent returns false.
	if handled := handleDeployResult(t.Context(), "other-agent", &messages.DeployResult{
		RequestId:     "req-unknown",
		ApplicationId: app.Id,
		Success:       true,
	}, &nop); handled {
		t.Error("expected foreign agent result to return false")
	}

	// Unknown request with no pending deployment or running event returns false.
	expectAsyncNotification(t)
	if handled := handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		RequestId:     "req-untracked",
		ApplicationId: app.Id,
		Success:       true,
	}, &nop); handled {
		t.Error("expected untracked DeployResult to return false")
	}

	// Tracked pending deployment returns true.
	if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-tracked"); err != nil {
		t.Fatalf("start deployment: %v", err)
	}
	expectAsyncNotification(t)
	if handled := handleDeployResult(t.Context(), "agent-1", &messages.DeployResult{
		RequestId:     "req-tracked",
		ApplicationId: app.Id,
		Success:       true,
	}, &nop); !handled {
		t.Error("expected tracked DeployResult to return true")
	}
}

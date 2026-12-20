package application_deployer

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// mockSender records what the deployer sends and reports a configurable
// connected/not-connected result, so tests need no real hub or agent.
type mockSender struct {
	connected           bool
	fileSyncUnsupported bool
	agentID             string
	sent                *messages.ServerMessage
}

func (m *mockSender) Send(agentID string, msg *messages.ServerMessage) bool {
	m.agentID = agentID
	m.sent = msg
	return m.connected
}

func (m *mockSender) SendWithCapability(agentID string, msg *messages.ServerMessage, _ string) (bool, bool) {
	if m.fileSyncUnsupported {
		return false, true
	}
	return m.Send(agentID, msg), false
}

func setupTestDB(t *testing.T) {
	t.Helper()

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
	if err := testDB.AutoMigrate(&models.Agent{}, &models.Repository{}, &models.Application{}, &models.AuditLog{}, &models.ApplicationEvent{}, &models.ApplicationDeployment{}); err != nil {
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

	if err := crypto.Init("test-secret-that-is-long-enough-32chars"); err != nil {
		t.Fatalf("failed to init crypto: %v", err)
	}
}

func seedApp(t *testing.T) models.Application {
	t.Helper()
	app := models.Application{
		Name:         crypto.EncryptedString("test-app"),
		AgentId:      "agent-1",
		SyncStatus:   models.UnknownSync,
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

func TestImageRetentionLogsLookupFailureAndReturnsNoPolicy(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	app.RollbackEnabled = true
	app.DeleteOldImages = true
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	var output strings.Builder
	logger := zerolog.New(&output)
	if got := ImageRetention(ctx, &app, &logger); got != nil {
		t.Fatalf("unexpected retention policy after canceled lookup: %v", got)
	}
	if !strings.Contains(output.String(), app.Id) || !strings.Contains(output.String(), context.Canceled.Error()) {
		t.Fatalf("expected application ID and lookup error in log, got %q", output.String())
	}
}

func TestTriggerApplicationDeploy_AgentConnected_MarksSyncingAndSends(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	nop := zerolog.Nop()

	app.DeleteOldImages = true

	sender := &mockSender{connected: true}
	d := NewApplicationDeployer(sender, &nop)

	if err := d.TriggerApplicationDeploy(context.Background(), &app, "version: '3.9'\n", "request-connected"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if sender.agentID != app.AgentId {
		t.Errorf("expected send to agent %q, got %q", app.AgentId, sender.agentID)
	}
	if sender.sent.GetDeployRequest() == nil {
		t.Fatal("expected a DeployRequest to be sent")
	}
	if got := sender.sent.GetDeployRequest().ApplicationId; got != app.Id {
		t.Errorf("expected DeployRequest for app %q, got %q", app.Id, got)
	}
	if got := sender.sent.GetDeployRequest().RequestId; got != "request-connected" {
		t.Errorf("expected request id %q, got %q", "request-connected", got)
	}
	if !sender.sent.GetDeployRequest().DeleteOldImages {
		t.Error("expected DeployRequest to carry DeleteOldImages=true")
	}

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(context.Background())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.SyncStatus != models.Syncing {
		t.Errorf("expected SyncStatus %q, got %q", models.Syncing, updated.SyncStatus)
	}
}

func TestTriggerApplicationDeploy_AgentNotConnected_MarksOutOfSync(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	nop := zerolog.Nop()

	sender := &mockSender{connected: false}
	d := NewApplicationDeployer(sender, &nop)

	requestID := "request-offline"
	if _, err := applicationevents.Start(t.Context(), applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceManual,
	}); err != nil {
		t.Fatalf("start event: %v", err)
	}
	err := d.TriggerApplicationDeploy(context.Background(), &app, "version: '3.9'\n", requestID)
	if err == nil {
		t.Fatal("expected error when agent not connected")
	}

	updated, dbErr := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(context.Background())
	if dbErr != nil {
		t.Fatalf("failed to load application: %v", dbErr)
	}
	if updated.SyncStatus != models.OutOfSync {
		t.Errorf("expected SyncStatus %q, got %q", models.OutOfSync, updated.SyncStatus)
	}
	event, eventErr := gorm.G[models.ApplicationEvent](db.DB).Where("request_id = ?", requestID).First(t.Context())
	if eventErr != nil {
		t.Fatalf("load application event: %v", eventErr)
	}
	if event.Status != models.ApplicationEventFailed || event.CompletedAt == nil {
		t.Fatalf("offline event not failed: %+v", event)
	}
}

func TestTriggerRollback_SendsTargetComposeAndPinnedImages(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	nop := zerolog.Nop()

	sender := &mockSender{connected: true}
	d := NewApplicationDeployer(sender, &nop)
	target := &models.ApplicationDeployment{
		ComposeFile: crypto.EncryptedString("services:\n  web:\n    image: nginx:1.27\n"),
		Images:      []models.DeployedImage{{Service: "web", ImageId: "sha256:web", PinnedRef: "nginx@sha256:web"}},
	}

	if err := d.TriggerRollback(context.Background(), &app, target, "request-rollback"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	req := sender.sent.GetDeployRequest()
	if req == nil {
		t.Fatal("expected a DeployRequest to be sent")
	}
	if req.ComposeFile != target.ComposeFile.String() || req.RequestId != "request-rollback" {
		t.Errorf("unexpected request: %+v", req)
	}
	if len(req.PinnedImages) != 1 || req.PinnedImages[0].Service != "web" || req.PinnedImages[0].PinnedRef != "nginx@sha256:web" {
		t.Errorf("expected the target's images to be pinned, got %v", req.PinnedImages)
	}
	count, err := gorm.G[models.ApplicationDeployment](db.DB).Count(context.Background(), "*")
	if err != nil {
		t.Fatalf("count deployments: %v", err)
	}
	if count != 0 {
		t.Errorf("a rollback must not record a new deployment, got %d", count)
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(context.Background())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.SyncStatus != models.Syncing {
		t.Errorf("expected SyncStatus %q, got %q", models.Syncing, updated.SyncStatus)
	}
}

func TestTriggerApplicationDeploy_AgentNotConnected_DiscardsDeployment(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	nop := zerolog.Nop()

	d := NewApplicationDeployer(&mockSender{connected: false}, &nop)
	if err := d.TriggerApplicationDeploy(context.Background(), &app, "services: {}\n", "request-offline"); err == nil {
		t.Fatal("expected an error for a disconnected agent")
	}

	count, err := gorm.G[models.ApplicationDeployment](db.DB).Count(context.Background(), "*")
	if err != nil {
		t.Fatalf("count deployments: %v", err)
	}
	if count != 0 {
		t.Errorf("expected the undispatched deployment to be discarded, got %d", count)
	}
}

func TestDeployAndRollbackAdditionalFiles(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	nop := zerolog.Nop()
	sender := &mockSender{connected: true, fileSyncUnsupported: true}
	d := NewApplicationDeployer(sender, &nop)
	bundle, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config/site.txt": []byte("current")})
	if err != nil {
		t.Fatal(err)
	}
	app.AdditionalFiles = bundle

	if err := d.TriggerApplicationDeploy(t.Context(), &app, app.ComposeFile.String(), "unsupported"); !errors.Is(err, ErrAgentFileSyncUnsupported) {
		t.Fatalf("expected an upgrade error, got %v", err)
	}
	if sender.sent != nil {
		t.Fatal("sent a deployment that the connected agent cannot apply")
	}
	sender.fileSyncUnsupported = false
	if err := d.TriggerApplicationDeploy(t.Context(), &app, app.ComposeFile.String(), "deploy"); err != nil {
		t.Fatal(err)
	}
	if got := sender.sent.GetDeployRequest().GetAdditionalFiles().GetFiles()["config/site.txt"]; string(got) != "current" {
		t.Fatalf("deployed file = %q", got)
	}
	snapshot, err := gorm.G[models.ApplicationDeployment](db.DB).Where("request_id = ?", "deploy").First(t.Context())
	if err != nil || snapshot.AdditionalFiles != app.AdditionalFiles {
		t.Fatalf("snapshot files = %q, error = %v", snapshot.AdditionalFiles, err)
	}

	oldFiles, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config/site.txt": []byte("old")})
	if err != nil {
		t.Fatal(err)
	}
	target := &models.ApplicationDeployment{AdditionalFiles: oldFiles}
	if err := d.TriggerRollback(t.Context(), &app, target, "rollback"); err != nil {
		t.Fatal(err)
	}
	if got := sender.sent.GetDeployRequest().GetAdditionalFiles().GetFiles()["config/site.txt"]; string(got) != "old" {
		t.Fatalf("rollback file = %q", got)
	}

	target.AdditionalFiles = ""
	if err := d.TriggerRollback(t.Context(), &app, target, "rollback-empty"); err != nil {
		t.Fatal(err)
	}
	if got := sender.sent.GetDeployRequest().GetAdditionalFiles(); got == nil || len(got.GetFiles()) != 0 {
		t.Fatalf("rollback to Compose-only snapshot needs an explicit empty set, got %v", got)
	}
}

func TestEmptyFilesDeploymentOnOlderAgent(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	app.PendingFilesRevision = "removed"
	nop := zerolog.Nop()
	sender := &mockSender{connected: true, fileSyncUnsupported: true}
	d := NewApplicationDeployer(sender, &nop)
	if err := d.TriggerApplicationDeploy(t.Context(), &app, app.ComposeFile.String(), "compose-only"); err != nil {
		t.Fatalf("an empty selection should work on an older agent: %v", err)
	}
	emptySnapshot, err := gorm.G[models.ApplicationDeployment](db.DB).Where("request_id = ?", "compose-only").First(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	app.CurrentDeploymentId = &emptySnapshot.Id
	if err := d.TriggerApplicationDeploy(t.Context(), &app, app.ComposeFile.String(), "compose-only-again"); err != nil {
		t.Fatalf("an empty snapshot should work on an older agent: %v", err)
	}

	bundle, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config/site.txt": []byte("a")})
	if err != nil {
		t.Fatal(err)
	}
	deployed := models.ApplicationDeployment{
		ApplicationId:   app.Id,
		AdditionalFiles: bundle,
		Status:          models.DeploymentSucceeded,
		Images:          []models.DeployedImage{},
	}
	if err := gorm.G[models.ApplicationDeployment](db.DB).Create(t.Context(), &deployed); err != nil {
		t.Fatal(err)
	}
	app.CurrentDeploymentId = &deployed.Id
	err = d.TriggerApplicationDeploy(t.Context(), &app, app.ComposeFile.String(), "remove-deployed-files")
	if !errors.Is(err, ErrAgentFileSyncUnsupported) {
		t.Fatalf("removing previously deployed files should require support: %v", err)
	}
}

func TestTriggerApplicationDeployOrDefer_OfflineQueuesCatchUp(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	prevErr := "previous failure"
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Updates(t.Context(), models.Application{LastSyncError: &prevErr}); err != nil {
		t.Fatalf("seed last sync error: %v", err)
	}
	nop := zerolog.Nop()
	d := NewApplicationDeployer(&mockSender{connected: false}, &nop)

	requestID := "req-deferred"
	if _, err := applicationevents.Start(t.Context(), applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		Type:          models.ApplicationEventCommitSync,
		Source:        models.ApplicationEventSourceRepositoryWebhook,
	}); err != nil {
		t.Fatalf("start event: %v", err)
	}

	err := TriggerOrDefer(t.Context(), d, &app, "services: {}\n", requestID)
	if !errors.Is(err, ErrDeploymentDeferred) {
		t.Fatalf("TriggerOrDefer() error = %v, want %v", err, ErrDeploymentDeferred)
	}

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if !updated.CatchUpPending {
		t.Error("expected CatchUpPending=true after offline deferred deploy")
	}
	if updated.SyncStatus != models.OutOfSync {
		t.Errorf("SyncStatus = %q, want %q", updated.SyncStatus, models.OutOfSync)
	}
	if updated.LastSyncError != nil && *updated.LastSyncError != "" {
		t.Errorf("expected LastSyncError cleared, got %q", *updated.LastSyncError)
	}

	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("request_id = ?", requestID).First(t.Context())
	if err != nil {
		t.Fatalf("load event: %v", err)
	}
	if event.Status != models.ApplicationEventDeferred || event.CompletedAt == nil ||
		event.ErrorMessage == nil || *event.ErrorMessage != DeferredOfflineMessage {
		t.Fatalf("unexpected deferred event: %+v", event)
	}

	count, err := gorm.G[models.ApplicationDeployment](db.DB).Count(t.Context(), "*")
	if err != nil {
		t.Fatalf("count deployments: %v", err)
	}
	if count != 0 {
		t.Errorf("expected undispatched deployment to be discarded, got %d", count)
	}
}

func TestTriggerRollback_ClearsCatchUpPending(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Update(t.Context(), "catch_up_pending", true); err != nil {
		t.Fatalf("set catch_up_pending: %v", err)
	}
	nop := zerolog.Nop()
	d := NewApplicationDeployer(&mockSender{connected: true}, &nop)

	target := &models.ApplicationDeployment{
		ComposeFile: crypto.EncryptedString("services: {}\n"),
	}
	if err := d.TriggerRollback(t.Context(), &app, target, "req-rb"); err != nil {
		t.Fatalf("TriggerRollback: %v", err)
	}

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.CatchUpPending {
		t.Error("expected rollback dispatch to clear CatchUpPending")
	}
}

func TestRequiresFileSync(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	required, err := RequiresFileSync(t.Context(), &app)
	if err != nil || required {
		t.Fatalf("RequiresFileSync(compose-only) = %v, %v; want false, nil", required, err)
	}

	bundle, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config/a.txt": []byte("hi")})
	if err != nil {
		t.Fatal(err)
	}
	app.AdditionalFiles = bundle
	required, err = RequiresFileSync(t.Context(), &app)
	if err != nil || !required {
		t.Fatalf("RequiresFileSync(with files) = %v, %v; want true, nil", required, err)
	}
}

type bufferFullSender struct{}

func (bufferFullSender) Send(string, *messages.ServerMessage) bool { return false }
func (bufferFullSender) SendWithCapability(string, *messages.ServerMessage, string) (bool, bool) {
	return false, false
}
func (bufferFullSender) SendStatus(string, *messages.ServerMessage, string) (bool, bool, bool) {
	return false, false, false
}

func TestTriggerApplicationDeployOrDefer_BufferFullDoesNotDefer(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	nop := zerolog.Nop()
	d := NewApplicationDeployer(bufferFullSender{}, &nop)

	requestID := "req-buf-full"
	if _, err := applicationevents.Start(t.Context(), applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		Type:          models.ApplicationEventCommitSync,
		Source:        models.ApplicationEventSourceRepositoryWebhook,
	}); err != nil {
		t.Fatalf("start event: %v", err)
	}

	err := TriggerOrDefer(t.Context(), d, &app, "services: {}\n", requestID)
	if !errors.Is(err, ErrSendBufferFull) {
		t.Fatalf("TriggerOrDefer(buffer full) error = %v, want %v", err, ErrSendBufferFull)
	}

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load app: %v", err)
	}
	if updated.CatchUpPending {
		t.Error("expected full send buffer not to set CatchUpPending")
	}
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("request_id = ?", requestID).First(t.Context())
	if err != nil {
		t.Fatalf("load event: %v", err)
	}
	if event.Status != models.ApplicationEventFailed {
		t.Errorf("event status = %q, want %q", event.Status, models.ApplicationEventFailed)
	}
}

func TestTriggerRollback_DiscardsPendingDeployments(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	if _, err := deployments.Start(t.Context(), &app, "services: {}\n", "req-pending"); err != nil {
		t.Fatalf("start pending deployment: %v", err)
	}
	nop := zerolog.Nop()
	d := NewApplicationDeployer(&mockSender{connected: true}, &nop)

	target := &models.ApplicationDeployment{
		ComposeFile: crypto.EncryptedString("services: {}\n"),
	}
	if err := d.TriggerRollback(t.Context(), &app, target, "req-rb"); err != nil {
		t.Fatalf("TriggerRollback: %v", err)
	}
	hasPending, err := deployments.HasPending(t.Context(), app.Id)
	if err != nil || hasPending {
		t.Fatalf("HasPending after TriggerRollback = %v, %v; want false, nil", hasPending, err)
	}
}

func TestTriggerCatchUpDeploy_AbortsOnStaleSnapshot(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t)
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("CatchUpPending", "Commit", "ComposeFile").
		Updates(t.Context(), models.Application{
			CatchUpPending: true,
			Commit:         "c1",
			ComposeFile:    crypto.EncryptedString("services:\n  web:\n    image: nginx:1\n"),
		}); err != nil {
		t.Fatalf("seed app: %v", err)
	}
	snapshot, err := gorm.G[models.Application](db.DB).Preload("Agent", nil).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load snapshot: %v", err)
	}
	// Simulate newer commit landing concurrently.
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Update(t.Context(), "commit", "c2"); err != nil {
		t.Fatalf("update commit: %v", err)
	}

	sender := &mockSender{connected: true}
	nop := zerolog.Nop()
	d := NewApplicationDeployer(sender, &nop)

	err = TriggerCatchUp(t.Context(), d, &snapshot, snapshot.ComposeFile.String(), "req-stale")
	if !errors.Is(err, deployments.ErrStaleSnapshot) {
		t.Fatalf("TriggerCatchUp(stale) error = %v, want %v", err, deployments.ErrStaleSnapshot)
	}
	if sender.sent != nil {
		t.Error("expected stale catch-up not to send a DeployRequest")
	}
}

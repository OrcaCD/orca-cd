package deployments

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func setupTestDB(t *testing.T) {
	t.Helper()

	testDB, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "deployments.db")), &gorm.Config{
		Logger: gormlogger.Discard,
	})
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err := testDB.AutoMigrate(&models.Application{}, &models.ApplicationEvent{}, &models.ApplicationDeployment{}); err != nil {
		t.Fatalf("migrate test db: %v", err)
	}
	sqlDB, err := testDB.DB()
	if err != nil {
		t.Fatalf("get sql db: %v", err)
	}
	previousDB := db.DB
	db.DB = testDB
	t.Cleanup(func() {
		db.DB = previousDB
		_ = sqlDB.Close()
	})

	if err := crypto.Init("test-secret-that-is-long-enough-32chars"); err != nil {
		t.Fatalf("init crypto: %v", err)
	}
}

func seedApp(t *testing.T, agentID string) models.Application {
	t.Helper()
	app := models.Application{
		Name:          crypto.EncryptedString("app"),
		RepositoryId:  "repository-1",
		AgentId:       agentID,
		SyncStatus:    models.Synced,
		HealthStatus:  models.Healthy,
		Branch:        "main",
		Commit:        "c1",
		CommitMessage: "first commit",
		Path:          "compose.yaml",
		ComposeFile:   crypto.EncryptedString("services: {}\n"),
	}
	if err := db.DB.Select("*").Create(&app).Error; err != nil {
		t.Fatalf("seed application: %v", err)
	}
	return app
}

func seedEvent(t *testing.T, appID, requestID string) models.ApplicationEvent {
	t.Helper()
	event := models.ApplicationEvent{
		ApplicationId: appID,
		RequestId:     &requestID,
		Type:          models.ApplicationEventDeployment,
		Source:        models.ApplicationEventSourceManual,
		Status:        models.ApplicationEventRunning,
	}
	if err := gorm.G[models.ApplicationEvent](db.DB).Create(t.Context(), &event); err != nil {
		t.Fatalf("seed event: %v", err)
	}
	return event
}

func loadApp(t *testing.T, id string) models.Application {
	t.Helper()
	app, err := gorm.G[models.Application](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	return app
}

func loadEvent(t *testing.T, id string) models.ApplicationEvent {
	t.Helper()
	event, err := gorm.G[models.ApplicationEvent](db.DB).Where("id = ?", id).First(t.Context())
	if err != nil {
		t.Fatalf("load event: %v", err)
	}
	return event
}

func deploymentsOf(t *testing.T, appID string) []models.ApplicationDeployment {
	t.Helper()
	deployments, err := gorm.G[models.ApplicationDeployment](db.DB).
		Where("application_id = ?", appID).
		Order("created_at, id").
		Find(t.Context())
	if err != nil {
		t.Fatalf("load deployments: %v", err)
	}
	return deployments
}

func startDeployment(t *testing.T, app *models.Application, requestID string) *models.ApplicationDeployment {
	t.Helper()
	deployment, err := Start(t.Context(), app, "services:\n  web:\n    image: nginx\n", requestID)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return deployment
}

func TestStartRecordsPendingDeploymentAndLinksEvent(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	event := seedEvent(t, app.Id, "req-1")

	deployment := startDeployment(t, &app, "req-1")

	if deployment.Status != models.DeploymentPending {
		t.Errorf("status = %q, want pending", deployment.Status)
	}
	if deployment.Commit != "c1" || deployment.CommitMessage != "first commit" {
		t.Errorf("commit = %q %q, want the application's commit", deployment.Commit, deployment.CommitMessage)
	}
	if got := deployment.ComposeFile.String(); got != "services:\n  web:\n    image: nginx\n" {
		t.Errorf("compose file = %q, want the dispatched one", got)
	}
	if got := loadEvent(t, event.Id).DeploymentId; got == nil || *got != deployment.Id {
		t.Errorf("event deployment = %v, want %q", got, deployment.Id)
	}
	if loadApp(t, app.Id).CurrentDeploymentId != nil {
		t.Error("a pending deployment must not become the current one")
	}
}

func TestStartDropsEarlierPendingDeployments(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	other := seedApp(t, "agent-1")
	staleEvent := seedEvent(t, app.Id, "req-1")
	startDeployment(t, &app, "req-1")
	otherPending := startDeployment(t, &other, "req-other")

	latest := startDeployment(t, &app, "req-2")

	deployments := deploymentsOf(t, app.Id)
	if len(deployments) != 1 || deployments[0].Id != latest.Id {
		t.Fatalf("expected only the latest pending deployment, got %v", deployments)
	}
	if got := loadEvent(t, staleEvent.Id).DeploymentId; got != nil {
		t.Errorf("expected the dropped deployment to be unlinked from its event, got %q", *got)
	}
	if got := deploymentsOf(t, other.Id); len(got) != 1 || got[0].Id != otherPending.Id {
		t.Errorf("expected other applications to keep their pending deployment, got %v", got)
	}
}

func TestSucceedRecordsImagesAndBecomesCurrent(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	deployment := startDeployment(t, &app, "req-1")

	found, err := Succeed(t.Context(), app.Id, "req-1", []*messages.ServiceImage{
		{Service: "web", ImageId: "sha256:web", PinnedRef: "nginx@sha256:aaa"},
		{Service: "", ImageId: "sha256:ignored"},
		{Service: "worker", ImageId: ""},
	}, 0)
	if err != nil {
		t.Fatalf("Succeed: %v", err)
	}
	if found == nil {
		t.Fatal("expected the pending deployment to be found")
	}

	got := deploymentsOf(t, app.Id)[0]
	if got.Status != models.DeploymentSucceeded {
		t.Errorf("status = %q, want succeeded", got.Status)
	}
	if got.DeployedAt == nil {
		t.Error("expected deployed_at to be set")
	}
	want := []models.DeployedImage{{Service: "web", ImageId: "sha256:web", PinnedRef: "nginx@sha256:aaa"}}
	if len(got.Images) != 1 || got.Images[0] != want[0] {
		t.Errorf("images = %v, want %v", got.Images, want)
	}
	if current := loadApp(t, app.Id).CurrentDeploymentId; current == nil || *current != deployment.Id {
		t.Errorf("current deployment = %v, want %q", current, deployment.Id)
	}
}

func TestSucceedIgnoresUnknownRequests(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	startDeployment(t, &app, "req-1")

	for _, requestID := range []string{"", "req-unknown"} {
		found, err := Succeed(t.Context(), app.Id, requestID, nil, 0)
		if err != nil {
			t.Fatalf("Succeed(%q): %v", requestID, err)
		}
		if found != nil {
			t.Errorf("Succeed(%q) found a deployment", requestID)
		}
	}
	if found, _ := Succeed(t.Context(), "other-app", "req-1", nil, 0); found != nil {
		t.Error("a request of another application must not match")
	}
	if loadApp(t, app.Id).CurrentDeploymentId != nil {
		t.Error("expected no current deployment")
	}
}

// A deployment that couldn't be recorded replaced the current one, so the
// earlier deployment must not count as running anymore.
func TestSucceedOfUnrecordedDeploymentClearsCurrent(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	startDeployment(t, &app, "req-1")
	if _, err := Succeed(t.Context(), app.Id, "req-1", nil, 0); err != nil {
		t.Fatalf("Succeed: %v", err)
	}
	if loadApp(t, app.Id).CurrentDeploymentId == nil {
		t.Fatal("expected a current deployment")
	}

	found, err := Succeed(t.Context(), app.Id, "req-unrecorded", nil, 0)
	if err != nil {
		t.Fatalf("Succeed: %v", err)
	}
	if found != nil {
		t.Error("expected no deployment to be found")
	}
	if current := loadApp(t, app.Id).CurrentDeploymentId; current != nil {
		t.Errorf("current deployment = %q, want none", *current)
	}
	if got := len(deploymentsOf(t, app.Id)); got != 1 {
		t.Errorf("expected the earlier deployment to be kept, got %d deployments", got)
	}
}

func TestClearCurrent(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	startDeployment(t, &app, "req-1")
	if _, err := Succeed(t.Context(), app.Id, "req-1", nil, 0); err != nil {
		t.Fatalf("Succeed: %v", err)
	}

	if err := ClearCurrent(t.Context(), app.Id); err != nil {
		t.Fatalf("ClearCurrent: %v", err)
	}
	if current := loadApp(t, app.Id).CurrentDeploymentId; current != nil {
		t.Errorf("current deployment = %q, want none", *current)
	}
}

func TestSucceedPrunesOldDeployments(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")

	var ids []string
	for i := range MaxPerApplication + 2 {
		requestID := fmt.Sprintf("req-%d", i)
		seedEvent(t, app.Id, requestID)
		deployment := startDeployment(t, &app, requestID)
		if _, err := Succeed(t.Context(), app.Id, requestID, nil, 0); err != nil {
			t.Fatalf("Succeed: %v", err)
		}
		ids = append(ids, deployment.Id)
		// deployed_at orders the deployments.
		time.Sleep(2 * time.Millisecond)
	}

	remaining := deploymentsOf(t, app.Id)
	if len(remaining) != MaxPerApplication {
		t.Fatalf("expected %d deployments, got %d", MaxPerApplication, len(remaining))
	}
	for _, deployment := range remaining {
		if deployment.Id == ids[0] || deployment.Id == ids[1] {
			t.Errorf("expected the oldest deployment %s to be pruned", deployment.Id)
		}
	}
	events, err := gorm.G[models.ApplicationEvent](db.DB).Where("deployment_id IN ?", ids[:2]).Find(t.Context())
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	if len(events) != 0 {
		t.Errorf("expected pruned deployments to be unlinked from their events, got %d", len(events))
	}
}

func TestDiscardDropsPendingDeployment(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	event := seedEvent(t, app.Id, "req-1")
	startDeployment(t, &app, "req-1")

	if _, err := Discard(t.Context(), app.Id, "req-1"); err != nil {
		t.Fatalf("Discard: %v", err)
	}

	if got := deploymentsOf(t, app.Id); len(got) != 0 {
		t.Errorf("expected no deployments, got %v", got)
	}
	if got := loadEvent(t, event.Id).DeploymentId; got != nil {
		t.Errorf("expected the event to be unlinked, got %q", *got)
	}
}

func TestDiscardKeepsSucceededDeployment(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	startDeployment(t, &app, "req-1")
	if _, err := Succeed(t.Context(), app.Id, "req-1", nil, 0); err != nil {
		t.Fatalf("Succeed: %v", err)
	}

	if _, err := Discard(t.Context(), app.Id, "req-1"); err != nil {
		t.Fatalf("Discard: %v", err)
	}
	if got := deploymentsOf(t, app.Id); len(got) != 1 {
		t.Errorf("expected the succeeded deployment to stay, got %v", got)
	}
}

func TestDiscardPendingForAgent(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	otherAgentApp := seedApp(t, "agent-2")
	succeededApp := seedApp(t, "agent-1")
	startDeployment(t, &app, "req-1")
	startDeployment(t, &otherAgentApp, "req-2")
	startDeployment(t, &succeededApp, "req-3")
	if _, err := Succeed(t.Context(), succeededApp.Id, "req-3", nil, 0); err != nil {
		t.Fatalf("Succeed: %v", err)
	}

	if err := DiscardPendingForAgent(t.Context(), "agent-1"); err != nil {
		t.Fatalf("DiscardPendingForAgent: %v", err)
	}

	if got := deploymentsOf(t, app.Id); len(got) != 0 {
		t.Errorf("expected the agent's pending deployment to be dropped, got %v", got)
	}
	if got := deploymentsOf(t, otherAgentApp.Id); len(got) != 1 {
		t.Errorf("expected other agents' deployments to stay, got %v", got)
	}
	if got := deploymentsOf(t, succeededApp.Id); len(got) != 1 {
		t.Errorf("expected succeeded deployments to stay, got %v", got)
	}
}

func TestDiscardAllPending(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	other := seedApp(t, "agent-2")
	startDeployment(t, &app, "req-1")
	startDeployment(t, &other, "req-2")
	if _, err := Succeed(t.Context(), other.Id, "req-2", nil, 0); err != nil {
		t.Fatalf("Succeed: %v", err)
	}

	if err := DiscardAllPending(t.Context()); err != nil {
		t.Fatalf("DiscardAllPending: %v", err)
	}

	if got := deploymentsOf(t, app.Id); len(got) != 0 {
		t.Errorf("expected pending deployments to be dropped, got %v", got)
	}
	if got := deploymentsOf(t, other.Id); len(got) != 1 {
		t.Errorf("expected succeeded deployments to stay, got %v", got)
	}
}

func TestInterruptPendingForAgent(t *testing.T) {
	setupTestDB(t)
	eligible := seedApp(t, "agent-1")
	rolledBack := seedApp(t, "agent-1")
	paused := seedApp(t, "agent-1")
	otherAgent := seedApp(t, "agent-2")

	now := time.Now()
	prevErr := "old error"
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", eligible.Id).
		Updates(t.Context(), models.Application{LastSyncError: &prevErr}); err != nil {
		t.Fatalf("set last sync error: %v", err)
	}
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", rolledBack.Id).
		Updates(t.Context(), models.Application{RolledBackAt: &now}); err != nil {
		t.Fatalf("mark rolled back: %v", err)
	}
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", paused.Id).
		Updates(t.Context(), models.Application{AutoSyncPaused: true}); err != nil {
		t.Fatalf("mark paused: %v", err)
	}

	eligibleEvent := seedEvent(t, eligible.Id, "req-eligible")
	rolledBackEvent := seedEvent(t, rolledBack.Id, "req-rolled-back")
	pausedEvent := seedEvent(t, paused.Id, "req-paused")
	otherEvent := seedEvent(t, otherAgent.Id, "req-other")
	unlinkedEvent := seedEvent(t, eligible.Id, "req-unlinked")

	startDeployment(t, &eligible, "req-eligible")
	startDeployment(t, &rolledBack, "req-rolled-back")
	startDeployment(t, &paused, "req-paused")
	startDeployment(t, &otherAgent, "req-other")

	hasPending, err := HasPending(t.Context(), eligible.Id)
	if err != nil || !hasPending {
		t.Fatalf("HasPending(eligible) = %v, %v; want true, nil", hasPending, err)
	}

	msg := "agent disconnected; queued for catch-up"
	deferredIDs, err := InterruptPendingForAgent(t.Context(), "agent-1", msg)
	if err != nil {
		t.Fatalf("InterruptPendingForAgent: %v", err)
	}
	if len(deferredIDs) != 3 {
		t.Fatalf("deferredIDs = %v, want 3 agent-1 apps", deferredIDs)
	}

	gotEligible := loadApp(t, eligible.Id)
	if !gotEligible.CatchUpPending {
		t.Error("expected eligible app to have CatchUpPending=true")
	}
	if gotEligible.LastSyncError != nil && *gotEligible.LastSyncError != "" {
		t.Errorf("expected eligible app LastSyncError cleared, got %q", *gotEligible.LastSyncError)
	}
	if !loadApp(t, rolledBack.Id).CatchUpPending {
		t.Error("rolled-back app with an intentional pending forward deploy must be marked for catch-up")
	}
	if !loadApp(t, paused.Id).CatchUpPending {
		t.Error("paused app with an intentional pending forward deploy must be marked for catch-up")
	}
	if loadApp(t, otherAgent.Id).CatchUpPending {
		t.Error("other agent's app must not be marked for catch-up")
	}

	for name, eventID := range map[string]string{
		"eligible":    eligibleEvent.Id,
		"rolled-back": rolledBackEvent.Id,
		"paused":      pausedEvent.Id,
	} {
		got := loadEvent(t, eventID)
		if got.Status != models.ApplicationEventDeferred || got.CompletedAt == nil ||
			got.ErrorMessage == nil || *got.ErrorMessage != msg {
			t.Errorf("%s event = %+v, want deferred with message %q", name, got, msg)
		}
	}
	if got := loadEvent(t, otherEvent.Id); got.Status != models.ApplicationEventRunning {
		t.Errorf("other agent event status = %q, want running", got.Status)
	}
	if got := loadEvent(t, unlinkedEvent.Id); got.Status != models.ApplicationEventRunning {
		t.Errorf("unlinked event status = %q, want running", got.Status)
	}

	for _, id := range []string{eligible.Id, rolledBack.Id, paused.Id} {
		if got := deploymentsOf(t, id); len(got) != 0 {
			t.Errorf("expected pending deployments for %s to be discarded, got %v", id, got)
		}
	}
	if got := deploymentsOf(t, otherAgent.Id); len(got) != 1 {
		t.Errorf("expected other agent pending deployment to stay, got %v", got)
	}
}

func TestStartIfCurrent_RejectsStaleSnapshot(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Update(t.Context(), "catch_up_pending", true); err != nil {
		t.Fatalf("set catch_up_pending: %v", err)
	}
	snapshot := loadApp(t, app.Id)

	// A newer commit lands before catch-up dispatches its snapshot.
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Update(t.Context(), "commit", "c2"); err != nil {
		t.Fatalf("advance commit: %v", err)
	}

	if _, err := StartIfCurrent(t.Context(), &snapshot, snapshot.ComposeFile.String(), "req-stale"); !errors.Is(err, ErrStaleSnapshot) {
		t.Fatalf("StartIfCurrent(stale commit) error = %v, want %v", err, ErrStaleSnapshot)
	}
	if got := deploymentsOf(t, app.Id); len(got) != 0 {
		t.Fatalf("expected no deployment recorded for stale snapshot, got %v", got)
	}

	// Reloading the fresh snapshot succeeds.
	fresh := loadApp(t, app.Id)
	if _, err := StartIfCurrent(t.Context(), &fresh, fresh.ComposeFile.String(), "req-fresh"); err != nil {
		t.Fatalf("StartIfCurrent(fresh) error = %v", err)
	}
	if got := deploymentsOf(t, app.Id); len(got) != 1 {
		t.Fatalf("expected 1 pending deployment, got %v", got)
	}
}

func TestDiscardPendingForApplication(t *testing.T) {
	setupTestDB(t)
	app1 := seedApp(t, "agent-1")
	app2 := seedApp(t, "agent-1")
	startDeployment(t, &app1, "req-1")
	startDeployment(t, &app2, "req-2")

	if err := DiscardPendingForApplication(t.Context(), app1.Id); err != nil {
		t.Fatalf("DiscardPendingForApplication: %v", err)
	}
	if got := deploymentsOf(t, app1.Id); len(got) != 0 {
		t.Errorf("expected app1 pending deployments discarded, got %v", got)
	}
	if got := deploymentsOf(t, app2.Id); len(got) != 1 {
		t.Errorf("expected app2 pending deployment preserved, got %v", got)
	}
}

func TestInterruptAllPending(t *testing.T) {
	setupTestDB(t)
	app1 := seedApp(t, "agent-1")
	app2 := seedApp(t, "agent-2")
	event1 := seedEvent(t, app1.Id, "req-1")
	startDeployment(t, &app1, "req-1")
	succeedDeployment(t, &app2, "req-2", 0)

	deferredIDs, err := InterruptAllPending(t.Context(), "hub restarted; queued for catch-up")
	if err != nil {
		t.Fatalf("InterruptAllPending: %v", err)
	}
	if len(deferredIDs) != 1 || deferredIDs[0] != app1.Id {
		t.Fatalf("deferredIDs = %v, want [%s]", deferredIDs, app1.Id)
	}
	if !loadApp(t, app1.Id).CatchUpPending {
		t.Error("expected app1 to have CatchUpPending=true")
	}
	if loadApp(t, app2.Id).CatchUpPending {
		t.Error("expected succeeded app2 to keep CatchUpPending=false")
	}
	if got := loadEvent(t, event1.Id); got.Status != models.ApplicationEventDeferred {
		t.Errorf("event1 status = %q, want deferred", got.Status)
	}
	if got := deploymentsOf(t, app1.Id); len(got) != 0 {
		t.Errorf("expected pending deployment to be dropped, got %v", got)
	}
	if got := deploymentsOf(t, app2.Id); len(got) != 1 {
		t.Errorf("expected succeeded deployment to stay, got %v", got)
	}
}

func TestRecordImageUpdate(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	event := seedEvent(t, app.Id, "req-image")

	deployment, err := RecordImageUpdate(t.Context(), app.Id, "req-image", []*messages.ServiceImage{
		{Service: "web", ImageId: "sha256:new", PinnedRef: "nginx@sha256:new"},
	}, 0)
	if err != nil {
		t.Fatalf("RecordImageUpdate: %v", err)
	}

	if deployment.Status != models.DeploymentSucceeded || deployment.DeployedAt == nil {
		t.Errorf("expected a succeeded deployment, got %+v", deployment)
	}
	if deployment.Commit != "c1" || deployment.ComposeFile.String() != "services: {}\n" {
		t.Errorf("expected the application's commit and compose file, got %q %q", deployment.Commit, deployment.ComposeFile.String())
	}
	if len(deployment.Images) != 1 || deployment.Images[0].ImageId != "sha256:new" {
		t.Errorf("images = %v", deployment.Images)
	}
	if got := loadEvent(t, event.Id).DeploymentId; got == nil || *got != deployment.Id {
		t.Errorf("event deployment = %v, want %q", got, deployment.Id)
	}
	if current := loadApp(t, app.Id).CurrentDeploymentId; current == nil || *current != deployment.Id {
		t.Errorf("current deployment = %v, want %q", current, deployment.Id)
	}
}

func succeedDeployment(t *testing.T, app *models.Application, requestID string, gate time.Duration, images ...*messages.ServiceImage) *models.ApplicationDeployment {
	t.Helper()
	startDeployment(t, app, requestID)
	deployment, err := Succeed(t.Context(), app.Id, requestID, images, gate)
	if err != nil {
		t.Fatalf("Succeed: %v", err)
	}
	if deployment == nil {
		t.Fatal("expected a deployment")
	}
	// deployed_at orders the deployments.
	time.Sleep(2 * time.Millisecond)
	return deployment
}

func setHealth(t *testing.T, appID string, health models.HealthStatus) {
	t.Helper()
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", appID).Update(t.Context(), "health_status", health); err != nil {
		t.Fatalf("set health: %v", err)
	}
}

func TestStartRecordsPreviousDeployment(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	first := succeedDeployment(t, &app, "req-1", 0)

	second := startDeployment(t, &app, "req-2")

	if second.PreviousDeploymentId == nil || *second.PreviousDeploymentId != first.Id {
		t.Errorf("previous deployment = %v, want %q", second.PreviousDeploymentId, first.Id)
	}
}

func TestSucceedWithHealthGate(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	first := succeedDeployment(t, &app, "req-1", 0)

	gated := succeedDeployment(t, &app, "req-2", 5*time.Minute)

	if gated.Status != models.DeploymentVerifying {
		t.Errorf("status = %q, want verifying", gated.Status)
	}
	if gated.VerifyUntil == nil || gated.VerifyUntil.Sub(*gated.DeployedAt) != 5*time.Minute {
		t.Errorf("verify until = %v, want 5m after %v", gated.VerifyUntil, gated.DeployedAt)
	}
	updated := loadApp(t, app.Id)
	if current := updated.CurrentDeploymentId; current == nil || *current != gated.Id {
		t.Errorf("current deployment = %v, want the verifying one", current)
	}
	if updated.HealthStatus != models.UnknownHealth {
		t.Errorf("health = %q, want unknown until the agent reports the new containers", updated.HealthStatus)
	}
	target, err := RollbackTarget(t.Context(), &app)
	if err != nil {
		t.Fatalf("RollbackTarget: %v", err)
	}
	if target == nil || target.Id != first.Id {
		t.Errorf("rollback target = %v, want the deployment before the verifying one", target)
	}

	// A waiting gate must not try to decrypt either file bundle.
	if err := db.DB.Exec("UPDATE application_deployments SET additional_files = X'01' WHERE id = ?", gated.Id).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.DB.Exec("UPDATE applications SET additional_files = X'01' WHERE id = ?", app.Id).Error; err != nil {
		t.Fatal(err)
	}
	verifying, err := AllVerifying(t.Context())
	if err != nil {
		t.Fatalf("AllVerifying: %v", err)
	}
	if len(verifying) != 1 || verifying[0].Id != gated.Id || verifying[0].Application.AgentId != app.AgentId {
		t.Errorf("expected the gated deployment to be verified, got %v", verifying)
	}
}

func TestVerifyAndReject(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	verified := succeedDeployment(t, &app, "req-1", time.Minute)

	if ok, err := Verify(t.Context(), verified); err != nil || !ok {
		t.Fatalf("Verify = %v, %v", ok, err)
	}
	if ok, _ := Verify(t.Context(), verified); ok {
		t.Error("a deployment must only be verified once")
	}
	if ok, _ := Reject(t.Context(), verified, "too late"); ok {
		t.Error("a verified deployment must not be rejected")
	}

	event := seedEvent(t, app.Id, "req-2")
	rejected := succeedDeployment(t, &app, "req-2", time.Minute)
	if ok, err := Reject(t.Context(), rejected, "unhealthy"); err != nil || !ok {
		t.Fatalf("Reject = %v, %v", ok, err)
	}
	if got := deploymentsOf(t, app.Id); len(got) != 1 || got[0].Id != verified.Id || got[0].Status != models.DeploymentSucceeded {
		t.Errorf("expected only the verified deployment to remain, got %v", got)
	}
	if loadApp(t, app.Id).CurrentDeploymentId != nil {
		t.Error("expected no current deployment after rejecting the running one")
	}
	if loadEvent(t, event.Id).DeploymentId != nil {
		t.Error("expected the rejected deployment to be unlinked from its event")
	}
}

func TestSupersede(t *testing.T) {
	for _, health := range []models.HealthStatus{models.Healthy, models.UnknownHealth} {
		t.Run(string(health), func(t *testing.T) {
			setupTestDB(t)
			app := seedApp(t, "agent-1")
			event := seedEvent(t, app.Id, "req-1")
			gated := succeedDeployment(t, &app, "req-1", time.Minute)
			setHealth(t, app.Id, health)

			next := startDeployment(t, &app, "req-2")

			completed := loadEvent(t, event.Id)
			deployments := deploymentsOf(t, app.Id)
			if health == models.Healthy {
				if completed.Status != models.ApplicationEventSucceeded {
					t.Errorf("event status = %q, want succeeded", completed.Status)
				}
				if len(deployments) != 2 || deployments[0].Status != models.DeploymentSucceeded {
					t.Errorf("expected the replaced deployment to succeed, got %v", deployments)
				}
				if next.PreviousDeploymentId == nil || *next.PreviousDeploymentId != gated.Id {
					t.Errorf("previous deployment = %v, want %q", next.PreviousDeploymentId, gated.Id)
				}
				return
			}
			if completed.Status != models.ApplicationEventFailed || completed.ErrorMessage == nil || *completed.ErrorMessage != supersededError {
				t.Errorf("unexpected event: %+v", completed)
			}
			if len(deployments) != 1 || deployments[0].Id != next.Id {
				t.Errorf("expected the replaced deployment to be dropped, got %v", deployments)
			}
		})
	}
}

func TestImageRetention(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	succeedDeployment(t, &app, "req-1", 0, &messages.ServiceImage{Service: "web", ImageId: "sha256:oldest"})
	succeedDeployment(t, &app, "req-2", 0, &messages.ServiceImage{Service: "web", ImageId: "sha256:good"}, &messages.ServiceImage{Service: "db", ImageId: "sha256:db"})
	succeedDeployment(t, &app, "req-3", time.Minute, &messages.ServiceImage{Service: "web", ImageId: "sha256:new"}, &messages.ServiceImage{Service: "db", ImageId: "sha256:db"})
	app = loadApp(t, app.Id)

	if retention, err := ImageRetention(t.Context(), &app); err != nil || retention != nil {
		t.Fatalf("expected no retention without automatic rollback, got %v, %v", retention, err)
	}

	app.RollbackEnabled = true
	app.DeleteOldImages = true
	retention, err := ImageRetention(t.Context(), &app)
	if err != nil {
		t.Fatalf("ImageRetention: %v", err)
	}
	keep := retention.GetKeepImageIds()
	slices.Sort(keep)
	if want := []string{"sha256:db", "sha256:good", "sha256:new"}; !slices.Equal(keep, want) {
		t.Errorf("keep = %v, want %v", keep, want)
	}
	if want := []string{"sha256:oldest"}; !slices.Equal(retention.GetRemoveImageIds(), want) {
		t.Errorf("remove = %v, want %v", retention.GetRemoveImageIds(), want)
	}
}

func TestImageRetentions(t *testing.T) {
	setupTestDB(t)
	gated := seedApp(t, "agent-1")
	succeedDeployment(t, &gated, "gated-1", 0, &messages.ServiceImage{Service: "web", ImageId: "sha256:good"})
	succeedDeployment(t, &gated, "gated-2", time.Minute, &messages.ServiceImage{Service: "web", ImageId: "sha256:new"})
	other := seedApp(t, "agent-1")
	succeedDeployment(t, &other, "other-1", 0, &messages.ServiceImage{Service: "web", ImageId: "sha256:old"})
	succeedDeployment(t, &other, "other-2", 0, &messages.ServiceImage{Service: "web", ImageId: "sha256:current"})
	ignored := seedApp(t, "agent-1")
	succeedDeployment(t, &ignored, "ignored-1", 0, &messages.ServiceImage{Service: "web", ImageId: "sha256:ignored"})
	apps := []models.Application{loadApp(t, gated.Id), loadApp(t, other.Id), loadApp(t, ignored.Id)}
	for i := range apps[:2] {
		apps[i].RollbackEnabled = true
		apps[i].DeleteOldImages = true
	}

	retentions, err := ImageRetentions(t.Context(), apps)
	if err != nil {
		t.Fatalf("ImageRetentions: %v", err)
	}

	if len(retentions) != 2 || retentions[ignored.Id] != nil {
		t.Fatalf("expected retentions of the applications that keep images, got %v", retentions)
	}
	keep := retentions[gated.Id].GetKeepImageIds()
	slices.Sort(keep)
	if want := []string{"sha256:good", "sha256:new"}; !slices.Equal(keep, want) || len(retentions[gated.Id].GetRemoveImageIds()) != 0 {
		t.Errorf("gated retention = %v, want to keep %v", retentions[gated.Id], want)
	}
	if got := retentions[other.Id]; !slices.Equal(got.GetKeepImageIds(), []string{"sha256:current"}) || !slices.Equal(got.GetRemoveImageIds(), []string{"sha256:old"}) {
		t.Errorf("other retention = %v, want to keep sha256:current and remove sha256:old", got)
	}
	if retentions, err := ImageRetentions(t.Context(), apps[2:]); err != nil || retentions != nil {
		t.Errorf("expected no retentions, got %v, %v", retentions, err)
	}
}

func startRollbackEvent(t *testing.T, appID, deploymentID string) models.ApplicationEvent {
	t.Helper()
	requestID := "rollback-" + deploymentID
	event := models.ApplicationEvent{
		ApplicationId: appID,
		RequestId:     &requestID,
		Type:          models.ApplicationEventRollback,
		Source:        models.ApplicationEventSourceManual,
		Status:        models.ApplicationEventRunning,
		DeploymentId:  &deploymentID,
	}
	if err := gorm.G[models.ApplicationEvent](db.DB).Create(t.Context(), &event); err != nil {
		t.Fatalf("seed rollback event: %v", err)
	}
	return event
}

func TestVerifyAndRejectCompleteTheirEvent(t *testing.T) {
	for _, verify := range []bool{true, false} {
		t.Run(map[bool]string{true: "verify", false: "reject"}[verify], func(t *testing.T) {
			setupTestDB(t)
			app := seedApp(t, "agent-1")
			event := seedEvent(t, app.Id, "req-1")
			gated := succeedDeployment(t, &app, "req-1", time.Minute)
			rollback := startRollbackEvent(t, app.Id, gated.Id)

			if verify {
				if ok, err := Verify(t.Context(), gated); err != nil || !ok {
					t.Fatalf("Verify = %v, %v", ok, err)
				}
			} else if ok, err := Reject(t.Context(), gated, "unhealthy"); err != nil || !ok {
				t.Fatalf("Reject = %v, %v", ok, err)
			}

			completed := loadEvent(t, event.Id)
			if verify && completed.Status != models.ApplicationEventSucceeded {
				t.Errorf("event status = %q, want succeeded", completed.Status)
			}
			if !verify && (completed.Status != models.ApplicationEventFailed || completed.ErrorMessage == nil || *completed.ErrorMessage != "unhealthy") {
				t.Errorf("unexpected event: %+v", completed)
			}
			if completed.CompletedAt == nil {
				t.Error("expected the event to be completed")
			}
			if got := loadEvent(t, rollback.Id); got.Status != models.ApplicationEventRunning {
				t.Errorf("rollback event status = %q, want it untouched", got.Status)
			}

			// The other outcome can't apply anymore, nor change the event.
			if verify {
				if ok, _ := Reject(t.Context(), gated, "late"); ok {
					t.Error("a verified deployment must not be rejected")
				}
			} else if ok, _ := Verify(t.Context(), gated); ok {
				t.Error("a rejected deployment must not be verified")
			}
			if got := loadEvent(t, event.Id); got.Status != completed.Status {
				t.Errorf("event status changed to %q", got.Status)
			}
		})
	}
}

func TestRejectForRollbackKeepsSourceEventRunning(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	event := seedEvent(t, app.Id, "req-1")
	gated := succeedDeployment(t, &app, "req-1", time.Minute)

	if ok, err := RejectForRollback(t.Context(), gated); err != nil || !ok {
		t.Fatalf("RejectForRollback = %v, %v", ok, err)
	}
	if got := loadEvent(t, event.Id); got.Status != models.ApplicationEventRunning || got.DeploymentId != nil {
		t.Errorf("expected source event to stay running without its rejected deployment, got %+v", got)
	}
	if ok, err := Verify(t.Context(), gated); err != nil || ok {
		t.Errorf("removed deployment should no longer be verifiable, got %v, %v", ok, err)
	}
	// Startup recovery must finish the event if the Hub stops between rejection
	// and the terminal status write.
	if recovered, err := applicationevents.RecoverRunning(t.Context(), "hub restarted"); err != nil || recovered != 1 {
		t.Fatalf("RecoverRunning = %d, %v, want one recovered event", recovered, err)
	}
	if got := loadEvent(t, event.Id); got.Status != models.ApplicationEventFailed {
		t.Errorf("recovered event status = %q, want failed", got.Status)
	}
}

func TestRejectKeepsDeploymentWhenEventCompletionFails(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	event := seedEvent(t, app.Id, "req-1")
	gated := succeedDeployment(t, &app, "req-1", time.Minute)
	if err := db.DB.Exec(`CREATE TRIGGER deny_event_completion
		BEFORE UPDATE OF status ON application_events
		BEGIN SELECT RAISE(ABORT, 'event is read-only'); END`).Error; err != nil {
		t.Fatalf("install database trigger: %v", err)
	}

	if ok, err := Reject(t.Context(), gated, "unhealthy"); err == nil || ok {
		t.Fatalf("Reject = %v, %v, want failure", ok, err)
	}
	if got := loadEvent(t, event.Id); got.Status != models.ApplicationEventRunning ||
		got.DeploymentId == nil || *got.DeploymentId != gated.Id {
		t.Errorf("expected running event to keep its deployment after failed rejection, got %+v", got)
	}
}

func TestRecordImageUpdateKeepsRunningDeploymentFiles(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	oldFiles, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config/site.txt": []byte("old")})
	if err != nil {
		t.Fatal(err)
	}
	app.AdditionalFiles = oldFiles
	active := succeedDeployment(t, &app, "req-original", 0)
	app.Commit = "new-settings"
	newFiles, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config/site.txt": []byte("new")})
	if err != nil {
		t.Fatal(err)
	}
	app.AdditionalFiles = newFiles
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("Commit", "AdditionalFiles").Updates(t.Context(), app); err != nil {
		t.Fatal(err)
	}

	deployment, err := RecordImageUpdate(t.Context(), app.Id, "req-image-files", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if deployment.Commit != active.Commit || deployment.AdditionalFiles != active.AdditionalFiles {
		t.Fatalf("image update recorded desired settings instead of the running snapshot: %+v", deployment)
	}
}

func TestOnlyMatchingSuccessfulDeploymentClearsFileRevision(t *testing.T) {
	setupTestDB(t)
	app := seedApp(t, "agent-1")
	saveRevision := func(revision string) {
		t.Helper()
		app.PendingFilesRevision = revision
		if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
			Select("PendingFilesRevision").Updates(t.Context(), app); err != nil {
			t.Fatal(err)
		}
	}
	saveRevision("first")
	startDeployment(t, &app, "first")
	if got := loadApp(t, app.Id).PendingFilesRevision; got != "first" {
		t.Fatalf("pending after dispatch = %q", got)
	}
	if _, err := Discard(t.Context(), app.Id, "first"); err != nil {
		t.Fatal(err)
	}
	if got := loadApp(t, app.Id).PendingFilesRevision; got != "first" {
		t.Fatalf("pending after failure = %q", got)
	}
	startDeployment(t, &app, "retry")
	saveRevision("newer")
	if _, err := Succeed(t.Context(), app.Id, "retry", nil, 0); err != nil {
		t.Fatal(err)
	}
	if got := loadApp(t, app.Id).PendingFilesRevision; got != "newer" {
		t.Fatalf("pending after stale success = %q", got)
	}
	succeedDeployment(t, &app, "newer", 0)
	if got := loadApp(t, app.Id).PendingFilesRevision; got != "" {
		t.Fatalf("pending after matching success = %q", got)
	}
}

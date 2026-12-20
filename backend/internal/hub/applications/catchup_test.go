package applications

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/shared/deployfiles"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

type fakeCatchUpHub struct {
	mu           sync.RWMutex
	ready        map[string]bool
	capabilities map[string][]string
}

func (f *fakeCatchUpHub) IsAgentReady(agentID string) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.ready[agentID]
}

func (f *fakeCatchUpHub) HasCapability(agentID, capability string) bool {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.Contains(f.capabilities[agentID], capability)
}

func (f *fakeCatchUpHub) setReady(agentID string, ready bool) {
	f.mu.Lock()
	if f.ready == nil {
		f.ready = map[string]bool{}
	}
	f.ready[agentID] = ready
	f.mu.Unlock()
}

func (f *fakeCatchUpHub) setCapabilities(agentID string, caps ...string) {
	f.mu.Lock()
	if f.capabilities == nil {
		f.capabilities = map[string][]string{}
	}
	f.capabilities[agentID] = caps
	f.mu.Unlock()
}

type recordingCatchUpDeployer struct {
	mu         sync.Mutex
	dispatched []dispatchedCatchUp
	onDeploy   func(app *models.Application, composeFile, requestID string) error
}

type dispatchedCatchUp struct {
	appID       string
	commit      string
	composeFile string
	requestID   string
}

func (r *recordingCatchUpDeployer) TriggerApplicationDeploy(ctx context.Context, app *models.Application, composeFile, requestID string) error {
	return r.TriggerApplicationDeployOrDefer(ctx, app, composeFile, requestID)
}

func (r *recordingCatchUpDeployer) TriggerApplicationDeployOrDefer(_ context.Context, app *models.Application, composeFile, requestID string) error {
	r.mu.Lock()
	fn := r.onDeploy
	r.mu.Unlock()
	if fn != nil {
		if err := fn(app, composeFile, requestID); err != nil {
			return err
		}
	}
	r.mu.Lock()
	r.dispatched = append(r.dispatched, dispatchedCatchUp{
		appID:       app.Id,
		commit:      app.Commit,
		composeFile: composeFile,
		requestID:   requestID,
	})
	r.mu.Unlock()
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).Update(context.Background(), "sync_status", models.Syncing); err != nil {
		return err
	}
	return nil
}

func (r *recordingCatchUpDeployer) TriggerCatchUpDeploy(ctx context.Context, app *models.Application, composeFile, requestID string) error {
	return r.TriggerApplicationDeployOrDefer(ctx, app, composeFile, requestID)
}

func (r *recordingCatchUpDeployer) TriggerRollback(context.Context, *models.Application, *models.ApplicationDeployment, string) error {
	return nil
}

func (r *recordingCatchUpDeployer) snapshot() []dispatchedCatchUp {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.dispatched)
}

func waitForCondition(t *testing.T, check func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func newTestCatchUp(t *testing.T, hub *fakeCatchUpHub) *CatchUpCoordinator {
	t.Helper()
	nop := zerolog.Nop()
	c := NewCatchUpCoordinator(&nop)
	c.hubOverride = hub
	c.dispatchDelay = 0
	c.slotTimeout = time.Second
	t.Cleanup(c.Stop)
	return c
}

func seedCatchUpApp(t *testing.T, repoID, agentID, name, commit, compose string, mutate func(*models.Application)) models.Application {
	t.Helper()
	app := models.Application{
		Name:           crypto.EncryptedString(name),
		RepositoryId:   repoID,
		AgentId:        agentID,
		SyncStatus:     models.OutOfSync,
		HealthStatus:   models.UnknownHealth,
		Branch:         "main",
		Commit:         commit,
		CommitMessage:  "commit " + commit,
		Path:           "compose.yml",
		ComposeFile:    crypto.EncryptedString(compose),
		CatchUpPending: true,
	}
	if mutate != nil {
		mutate(&app)
	}
	if err := db.DB.Select("*").Create(&app).Error; err != nil {
		t.Fatalf("seed app %s: %v", name, err)
	}
	return app
}

func TestCatchUpCoordinator_DeploysOnlyEligiblePendingApps(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	otherAgent := seedAgent(t)

	now := time.Now()
	eligible := seedCatchUpApp(t, repo.Id, agent.Id, "eligible", "rev-2", "services:\n  web:\n    image: nginx:2\n", nil)
	seedCatchUpApp(t, repo.Id, agent.Id, "not-pending", "rev-1", "services: {}\n", func(a *models.Application) {
		a.CatchUpPending = false
	})
	// A rolled-back app with no newer commit has CatchUpPending=false and stays untouched.
	seedCatchUpApp(t, repo.Id, agent.Id, "rolled-back-idle", "rev-1", "services: {}\n", func(a *models.Application) {
		a.RolledBackAt = &now
		a.CatchUpPending = false
	})
	// A rolled-back app that received an intentional fix commit (or manual sync) has CatchUpPending=true and must catch up.
	rolledBackPending := seedCatchUpApp(t, repo.Id, agent.Id, "rolled-back-fix", "rev-fix", "services:\n  web:\n    image: nginx:3\n", func(a *models.Application) {
		a.RolledBackAt = &now
	})
	// A paused app that was manually synced while offline also has CatchUpPending=true and must catch up.
	pausedPending := seedCatchUpApp(t, repo.Id, agent.Id, "paused-manual", "rev-manual", "services:\n  web:\n    image: nginx:4\n", func(a *models.Application) {
		a.AutoSyncPaused = true
	})
	// An app with an active pending deployment stays untouched, whereas an
	// orphaned Syncing app with no pending deployment is recovered and caught up.
	activelySyncing := seedCatchUpApp(t, repo.Id, agent.Id, "actively-syncing", "rev-1", "services: {}\n", func(a *models.Application) {
		a.SyncStatus = models.Syncing
	})
	if _, err := deployments.Start(t.Context(), &activelySyncing, "services: {}\n", "req-active"); err != nil {
		t.Fatalf("seed active pending deployment: %v", err)
	}
	orphanedSyncing := seedCatchUpApp(t, repo.Id, agent.Id, "orphaned-syncing", "rev-orphan", "services: {}\n", func(a *models.Application) {
		a.SyncStatus = models.Syncing
	})
	seedCatchUpApp(t, repo.Id, otherAgent.Id, "other-agent", "rev-1", "services: {}\n", nil)

	rec := &recordingCatchUpDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = rec
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	hub := &fakeCatchUpHub{}
	c := newTestCatchUp(t, hub)
	c.maxConcurrent = 10

	// Agent is not ready yet (e.g. Docker unreachable) — must not dispatch.
	c.Schedule(agent.Id)
	time.Sleep(30 * time.Millisecond)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("expected no dispatches while agent is not ready, got %+v", got)
	}

	hub.setReady(agent.Id, true)
	c.Schedule(agent.Id)

	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 4
	}, "eligible catch-up dispatches")
	// Give the goroutine a moment to settle and ensure no extras are dispatched.
	time.Sleep(30 * time.Millisecond)

	got := rec.snapshot()
	gotIDs := make([]string, 0, len(got))
	var eligibleReqID string
	for _, d := range got {
		gotIDs = append(gotIDs, d.appID)
		if d.appID == eligible.Id {
			eligibleReqID = d.requestID
		}
	}
	wantIDs := []string{eligible.Id, rolledBackPending.Id, pausedPending.Id, orphanedSyncing.Id}
	slices.Sort(gotIDs)
	slices.Sort(wantIDs)
	if !slices.Equal(gotIDs, wantIDs) {
		t.Fatalf("dispatched app IDs = %v, want %v", gotIDs, wantIDs)
	}

	events := loadAppEvents(t, eligible.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 reconnect deployment event, got %d", len(events))
	}
	if events[0].Type != models.ApplicationEventDeployment ||
		events[0].Source != models.ApplicationEventSourceAgentReconnect ||
		events[0].CommitHash == nil || *events[0].CommitHash != "rev-2" ||
		events[0].RequestId == nil || *events[0].RequestId != eligibleReqID {
		t.Errorf("unexpected reconnect event: %+v", events[0])
	}
}

func TestCatchUpCoordinator_ChecksFileSyncCapabilityBeforeDispatch(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)

	bundle, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"config/app.conf": []byte("a=1")})
	if err != nil {
		t.Fatal(err)
	}
	app := seedCatchUpApp(t, repo.Id, agent.Id, "with-files", "rev-files", "services: {}\n", func(a *models.Application) {
		a.AdditionalFilePaths = []string{"config/app.conf"}
		a.AdditionalFiles = bundle
	})

	rec := &recordingCatchUpDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = rec
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	hub := &fakeCatchUpHub{}
	hub.setReady(agent.Id, true)
	c := newTestCatchUp(t, hub)

	// Older agent without deployment-files capability: skips dispatch, records upgrade message, keeps CatchUpPending=true.
	c.Schedule(agent.Id)
	waitForCondition(t, func() bool {
		loaded, loadErr := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
		return loadErr == nil && loaded.LastSyncError != nil && *loaded.LastSyncError != ""
	}, "capability upgrade error recorded")

	if len(rec.snapshot()) != 0 {
		t.Fatalf("expected no deploy on agent lacking capability, got %+v", rec.snapshot())
	}
	loaded, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load app: %v", err)
	}
	if !loaded.CatchUpPending {
		t.Error("expected CatchUpPending to stay true until upgraded agent connects")
	}
	if loaded.LastSyncError == nil || *loaded.LastSyncError != application_deployer.ErrAgentFileSyncUnsupported.Error() {
		t.Errorf("LastSyncError = %v, want %q", loaded.LastSyncError, application_deployer.ErrAgentFileSyncUnsupported.Error())
	}

	// Upgraded agent reconnects with deployment-files capability -> catches up!
	hub.setCapabilities(agent.Id, deployfiles.Capability)
	c.Schedule(agent.Id)
	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 1
	}, "catch-up dispatch after agent upgrade")
}

func TestCatchUpCoordinator_BoundsConcurrencyAndPacesSlots(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)

	app1 := seedCatchUpApp(t, repo.Id, agent.Id, "app-1", "c1", "services: {}\n", nil)
	app2 := seedCatchUpApp(t, repo.Id, agent.Id, "app-2", "c2", "services: {}\n", nil)
	seedCatchUpApp(t, repo.Id, agent.Id, "app-3", "c3", "services: {}\n", nil)
	seedCatchUpApp(t, repo.Id, agent.Id, "app-4", "c4", "services: {}\n", nil)

	rec := &recordingCatchUpDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = rec
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	hub := &fakeCatchUpHub{}
	hub.setReady(agent.Id, true)
	c := newTestCatchUp(t, hub)
	c.maxConcurrent = 2
	c.slotTimeout = 5 * time.Second

	c.Schedule(agent.Id)

	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 2
	}, "initial 2 bounded dispatches")
	time.Sleep(40 * time.Millisecond)
	if got := len(rec.snapshot()); got != 2 {
		t.Fatalf("expected concurrency bound of 2, got %d dispatches", got)
	}

	// Completing app1 and app2 opens slots for app3 and app4.
	c.NotifyDeployComplete(agent.Id, app1.Id)
	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 3
	}, "third dispatch after first slot freed")

	c.NotifyDeployComplete(agent.Id, app2.Id)
	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 4
	}, "fourth dispatch after second slot freed")
}

func TestCatchUpCoordinator_CancelAgentStopsRemainingDispatches(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)

	seedCatchUpApp(t, repo.Id, agent.Id, "app-1", "c1", "services: {}\n", nil)
	app2 := seedCatchUpApp(t, repo.Id, agent.Id, "app-2", "c2", "services: {}\n", nil)

	rec := &recordingCatchUpDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = rec
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	hub := &fakeCatchUpHub{}
	hub.setReady(agent.Id, true)
	c := newTestCatchUp(t, hub)
	c.maxConcurrent = 1
	c.slotTimeout = 5 * time.Second

	c.Schedule(agent.Id)
	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 1
	}, "first app dispatched")

	// Simulate disconnect while app-1 is still in flight: app-2 must stay queued.
	hub.setReady(agent.Id, false)
	c.CancelAgent(agent.Id)
	time.Sleep(40 * time.Millisecond)

	if got := len(rec.snapshot()); got != 1 {
		t.Fatalf("expected second app not dispatched after CancelAgent, got %d", got)
	}
	loaded2, err := gorm.G[models.Application](db.DB).Where("id = ?", app2.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load app-2: %v", err)
	}
	if !loaded2.CatchUpPending || loaded2.SyncStatus == models.Syncing {
		t.Errorf("app-2 should remain pending catch-up after disconnect: %+v", loaded2)
	}
}

func TestCatchUpCoordinator_PreservesInFlightAcrossPasses(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)

	app1 := seedCatchUpApp(t, repo.Id, agent.Id, "app-1", "c1", "services: {}\n", nil)
	seedCatchUpApp(t, repo.Id, agent.Id, "app-2", "c2", "services: {}\n", nil)

	rec := &recordingCatchUpDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = rec
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	hub := &fakeCatchUpHub{}
	hub.setReady(agent.Id, true)
	c := newTestCatchUp(t, hub)
	c.maxConcurrent = 2
	c.slotTimeout = 5 * time.Second

	// Pass 1 dispatches app-1 and app-2 and finishes while both remain in flight.
	c.Schedule(agent.Id)
	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 2
	}, "initial 2 dispatches")
	waitForCondition(t, func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		state := c.agents[agent.Id]
		return state != nil && !state.running && len(state.inFlight) == 2
	}, "pass 1 finished while tracking 2 in-flight deploys")

	// A 3rd app becomes pending and triggers pass 2 while pass 1 deploys are still in flight.
	seedCatchUpApp(t, repo.Id, agent.Id, "app-3", "c3", "services: {}\n", nil)
	c.Schedule(agent.Id)
	time.Sleep(30 * time.Millisecond)
	if got := len(rec.snapshot()); got != 2 {
		t.Fatalf("expected pass 2 to respect in-flight limit from pass 1, got %d dispatches", got)
	}

	c.NotifyDeployComplete(agent.Id, app1.Id)
	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 3
	}, "app-3 dispatched after slot freed")
}

func TestCatchUpCoordinator_StopCancelsAndIgnoresLaterSchedules(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)

	seedCatchUpApp(t, repo.Id, agent.Id, "app-1", "c1", "services: {}\n", nil)
	seedCatchUpApp(t, repo.Id, agent.Id, "app-2", "c2", "services: {}\n", nil)

	rec := &recordingCatchUpDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = rec
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	hub := &fakeCatchUpHub{}
	hub.setReady(agent.Id, true)
	nop := zerolog.Nop()
	c := NewCatchUpCoordinator(&nop)
	c.hubOverride = hub
	c.dispatchDelay = 0
	c.maxConcurrent = 1
	c.slotTimeout = 5 * time.Second

	c.Schedule(agent.Id)
	waitForCondition(t, func() bool {
		return len(rec.snapshot()) == 1
	}, "first dispatch before stop")

	c.Stop()
	// Scheduling after Stop must be a safe no-op without panicking or dispatching.
	c.Schedule(agent.Id)
	if got := len(rec.snapshot()); got != 1 {
		t.Fatalf("expected no further dispatches after Stop, got %d", got)
	}
}

func TestCatchUpCoordinator_StaleSnapshotAbortsWithoutDispatch(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)

	app := seedCatchUpApp(t, repo.Id, agent.Id, "app-stale", "c1", "services: {}\n", nil)

	rec := &recordingCatchUpDeployer{
		onDeploy: func(*models.Application, string, string) error {
			return deployments.ErrStaleSnapshot
		},
	}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = rec
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	hub := &fakeCatchUpHub{}
	hub.setReady(agent.Id, true)
	c := newTestCatchUp(t, hub)

	c.Schedule(agent.Id)
	waitForCondition(t, func() bool {
		events := loadAppEvents(t, app.Id)
		return len(events) == 1 && events[0].Status == models.ApplicationEventNoChange
	}, "stale catch-up event completed as no_change")
	if len(rec.snapshot()) != 0 {
		t.Fatalf("expected no dispatch recorded on stale snapshot, got %+v", rec.snapshot())
	}
}

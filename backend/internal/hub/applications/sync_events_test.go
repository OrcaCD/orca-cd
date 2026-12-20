package applications

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/githubactions"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

func loadAppEvents(t *testing.T, applicationID string) []models.ApplicationEvent {
	t.Helper()
	events, err := gorm.G[models.ApplicationEvent](db.DB).
		Where("application_id = ?", applicationID).
		Order("created_at ASC").
		Find(t.Context())
	if err != nil {
		t.Fatalf("failed to load application events: %v", err)
	}
	return events
}

func TestProcessSyncJobRepositoryPollingRecordedCommitPreservesFailureState(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)
	previousError := "previous failure"
	if _, err := gorm.G[models.Application](db.DB).
		Where("id = ?", app.Id).
		Select("SyncStatus", "LastSyncError").
		Updates(t.Context(), models.Application{
			SyncStatus:    models.OutOfSync,
			LastSyncError: &previousError,
		}); err != nil {
		t.Fatalf("failed to set application pre-state: %v", err)
	}

	fetched := false
	provider := &mockProvider{fileContent: compose, onGetFileContent: func() { fetched = true }}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: app.Commit, CommitMessage: "same",
		Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}, &nop)

	if fetched {
		t.Error("expected compose file fetch to be skipped for a recorded commit")
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.SyncStatus != models.OutOfSync {
		t.Errorf("expected SyncStatus %q, got %q", models.OutOfSync, updated.SyncStatus)
	}
	if updated.LastSyncedAt != nil {
		t.Errorf("expected LastSyncedAt to remain nil, got %v", updated.LastSyncedAt)
	}
	if updated.LastSyncError == nil || *updated.LastSyncError != previousError {
		t.Errorf("expected LastSyncError %q, got %v", previousError, updated.LastSyncError)
	}
	if events := loadAppEvents(t, app.Id); len(events) != 0 {
		t.Fatalf("expected no events for a recorded commit poll, got %d", len(events))
	}
}

func TestProcessSyncJobPollingNewCommitUnchangedComposeRecordsNoChange(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)

	provider := &mockProvider{fileContent: compose}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: "new-sha", CommitMessage: "new commit",
		Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	event := events[0]
	if event.Type != models.ApplicationEventCommitSync ||
		event.Source != models.ApplicationEventSourceRepositoryPolling ||
		event.Status != models.ApplicationEventNoChange {
		t.Fatalf("unexpected event: %+v", event)
	}
	if event.CommitHash == nil || *event.CommitHash != "new-sha" {
		t.Errorf("expected commit hash %q, got %v", "new-sha", event.CommitHash)
	}
	if event.CompletedAt == nil {
		t.Error("expected no_change event to be completed")
	}

	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load application: %v", err)
	}
	if updated.LastSyncSource == nil || *updated.LastSyncSource != models.ApplicationEventSourceRepositoryPolling {
		t.Errorf("expected LastSyncSource %q, got %v", models.ApplicationEventSourceRepositoryPolling, updated.LastSyncSource)
	}
}

func TestProcessSyncJobUnchangedComposeStatusUpdateFailureRecordsFailedEvent(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)

	if err := db.DB.Exec(`CREATE TRIGGER fail_application_status_update
		BEFORE UPDATE ON applications
		BEGIN
			SELECT RAISE(FAIL, 'forced application update failure');
		END`).Error; err != nil {
		t.Fatalf("failed to create update trigger: %v", err)
	}

	provider := &mockProvider{fileContent: compose}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: "new-sha", CommitMessage: "new commit",
		Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Status != models.ApplicationEventFailed || events[0].ErrorMessage == nil {
		t.Fatalf("expected failed event with error message, got %+v", events[0])
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load application: %v", err)
	}
	if updated.Commit != app.Commit {
		t.Fatalf("expected commit to remain %q, got %q", app.Commit, updated.Commit)
	}
}

func TestProcessSyncJobManualIdenticalCommitRecordsNoChangeWithActor(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)

	actorID, actorName := "user-1", "Alex"
	provider := &mockProvider{fileContent: compose}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: app.Commit, CommitMessage: app.CommitMessage,
		Origin: SyncOrigin{
			Source:      models.ApplicationEventSourceManual,
			ActorUserID: &actorID,
			ActorName:   &actorName,
		},
	}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 event for explicit no-op sync, got %d", len(events))
	}
	event := events[0]
	if event.Status != models.ApplicationEventNoChange || event.Source != models.ApplicationEventSourceManual {
		t.Fatalf("unexpected event: %+v", event)
	}
	if event.ActorUserId == nil || *event.ActorUserId != actorID {
		t.Errorf("expected actor user id %q, got %v", actorID, event.ActorUserId)
	}
	if event.ActorName == nil || *event.ActorName != actorName {
		t.Errorf("expected actor name %q, got %v", actorName, event.ActorName)
	}
}

func TestProcessSyncJobComposeChangedPassesEventRequestIDToDeployer(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services: {}\n")

	stub := &stubDeployer{}
	prev := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = stub
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = prev })

	provider := &mockProvider{fileContent: "services:\n  app: {}\n"}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: "new-sha", CommitMessage: "new commit",
		Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryWebhook},
	}, &nop)

	if stub.requestID == "" {
		t.Fatal("expected deployer to receive the event request id")
	}
	event, err := gorm.G[models.ApplicationEvent](db.DB).
		Where("request_id = ?", stub.requestID).First(t.Context())
	if err != nil {
		t.Fatalf("failed to load event by request id: %v", err)
	}
	if event.Status != models.ApplicationEventRunning {
		t.Fatalf("expected running event awaiting deploy result, got %q", event.Status)
	}
	if event.Type != models.ApplicationEventCommitSync ||
		event.Source != models.ApplicationEventSourceRepositoryWebhook {
		t.Fatalf("unexpected event: %+v", event)
	}
}

func TestProcessSyncJobChangedComposeFailures(t *testing.T) {
	for _, stage := range []string{"reload", "missing deployer", "save", "dispatch"} {
		t.Run(stage, func(t *testing.T) {
			setupTestDB(t)
			repo := seedRepo(t)
			app := seedApp(t, repo.Id, seedAgent(t).Id, "services: {}\n")
			provider := &mockProvider{fileContent: composeWithoutConfig}
			stub := &stubDeployer{}
			prev := application_deployer.DefaultApplicationDeployer
			application_deployer.DefaultApplicationDeployer = stub
			t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = prev })

			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var wantError string
			switch stage {
			case "reload":
				provider.onGetFileContent = cancel
				wantError = "failed to load the application"
			case "missing deployer":
				application_deployer.DefaultApplicationDeployer = nil
				wantError = "application deployer not initialized"
			case "save":
				if err := db.DB.Exec(`CREATE TRIGGER fail_save BEFORE UPDATE OF compose_file ON applications
					BEGIN SELECT RAISE(FAIL, 'save failed'); END`).Error; err != nil {
					t.Fatal(err)
				}
				wantError = "failed to persist application files"
			case "dispatch":
				stub.err = errors.New("dispatch failed")
			}

			nop := zerolog.Nop()
			processSyncJob(ctx, syncJob{
				Application: app, Repository: repo, RepositoryProvider: provider,
				Commit: "new-sha", Origin: SyncOrigin{Source: models.ApplicationEventSourceManual},
			}, &nop)
			got := loadApp(t, app.Id)
			if got.SyncStatus != models.OutOfSync {
				t.Fatalf("expected out of sync, got %q", got.SyncStatus)
			}
			if stage == "dispatch" {
				if !stub.called || got.Commit != "new-sha" || got.ComposeFile.String() != provider.fileContent {
					t.Fatal("expected the new revision to be saved before dispatch")
				}
				return
			}
			if stub.called || got.Commit != app.Commit || got.ComposeFile != app.ComposeFile {
				t.Fatal("failed sync persisted or dispatched the new revision")
			}
			events := loadAppEvents(t, app.Id)
			if len(events) != 1 || events[0].Status != models.ApplicationEventFailed ||
				events[0].ErrorMessage == nil || !strings.Contains(*events[0].ErrorMessage, wantError) {
				t.Fatalf("expected sync failure containing %q, got %+v", wantError, events)
			}
		})
	}
}

func TestProcessSyncJobFetchFailureRecordsFailedEvent(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services: {}\n")

	provider := &mockProvider{fileContentErr: errors.New("boom")}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: "new-sha", CommitMessage: "new commit",
		Origin: SyncOrigin{Source: models.ApplicationEventSourceGitHubActions},
	}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	event := events[0]
	if event.Status != models.ApplicationEventFailed || event.ErrorMessage == nil {
		t.Fatalf("expected failed event with error message, got %+v", event)
	}
}

func TestProcessSyncJobCanceledContextStillCompletesFailedEvent(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services: {}\n")

	ctx, cancel := context.WithCancel(t.Context())
	provider := &mockProvider{
		fileContentErr:   errors.New("request canceled"),
		onGetFileContent: cancel,
	}
	nop := zerolog.Nop()
	processSyncJob(ctx, syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: "new-sha", CommitMessage: "new commit",
		Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryWebhook},
	}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 event, got %d", len(events))
	}
	if events[0].Status != models.ApplicationEventFailed {
		t.Fatalf("expected canceled sync event to be failed, got %+v", events[0])
	}
	if events[0].CompletedAt == nil {
		t.Fatal("expected canceled sync event to be completed")
	}
}

func TestSyncApplicationsResolverFailureRecordsFailedEvents(t *testing.T) {
	setupTestDB(t)
	setupSyncQueue(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services: {}\n")

	provider := &mockProvider{latestCommitErr: errors.New("connection refused")}
	nop := zerolog.Nop()
	SyncApplications(t.Context(), &repo, provider, []models.Application{app},
		LatestCommit(provider, &repo),
		SyncOrigin{Source: models.ApplicationEventSourceManual}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 failed event, got %d", len(events))
	}
	if events[0].Status != models.ApplicationEventFailed || events[0].ErrorMessage == nil {
		t.Fatalf("expected failed event with error message, got %+v", events[0])
	}
}

func TestSyncApplicationsCanceledResolverStillRecordsFailedEvent(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services: {}\n")

	ctx, cancel := context.WithCancel(t.Context())
	resolve := func(context.Context, string) (string, string, error) {
		cancel()
		return "", "", errors.New("request canceled")
	}
	nop := zerolog.Nop()
	SyncApplications(ctx, &repo, &mockProvider{}, []models.Application{app}, resolve,
		SyncOrigin{Source: models.ApplicationEventSourceManual}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 || events[0].Status != models.ApplicationEventFailed || events[0].CompletedAt == nil {
		t.Fatalf("expected completed failed event, got %+v", events)
	}
}

func TestSyncApplicationsMissingQueueRecordsFailedEvents(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services: {}\n")

	prev := DefaultQueue
	DefaultQueue = nil
	t.Cleanup(func() { DefaultQueue = prev })

	provider := &mockProvider{}
	nop := zerolog.Nop()
	SyncApplications(t.Context(), &repo, provider, []models.Application{app},
		StaticCommit("new-sha", "new commit"),
		SyncOrigin{Source: models.ApplicationEventSourceRepositoryWebhook}, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 failed event, got %d", len(events))
	}
	if events[0].Status != models.ApplicationEventFailed {
		t.Fatalf("expected failed event, got %+v", events[0])
	}
}

func TestQueueEnqueueFullQueueRecordsFailedEvent(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)

	nop := zerolog.Nop()
	q := NewQueue(&nop)

	capacity := cap(q.jobs)
	apps := make([]models.Application, capacity+1)
	for i := range apps {
		apps[i] = seedApp(t, repo.Id, agent.Id, "services: {}\n")
	}

	provider := &mockProvider{}
	triggerID := "workflow-trigger"
	q.Enqueue(&repo, provider, apps, "new-sha", "new commit", SyncOrigin{
		Source: models.ApplicationEventSourceGitHubActions, TriggerID: &triggerID,
	})

	dropped := apps[capacity]
	events := loadAppEvents(t, dropped.Id)
	if len(events) != 1 {
		t.Fatalf("expected 1 failed event for dropped job, got %d", len(events))
	}
	if events[0].Status != models.ApplicationEventFailed || events[0].TriggerId == nil || *events[0].TriggerId != triggerID {
		t.Fatalf("expected failed event linked to the trigger, got %+v", events[0])
	}
	for _, queued := range apps[:capacity] {
		if got := loadAppEvents(t, queued.Id); len(got) != 0 {
			t.Fatalf("expected no events for queued app before processing, got %d", len(got))
		}
	}
}

var _ repositories.Provider = (*mockProvider)(nil)

type fileSyncProvider struct {
	mockProvider
	contentByPath map[string]string
	missingErr    error
	refs          []string
}

func (p *fileSyncProvider) GetFileContent(_ context.Context, _ *models.Repository, ref, path string) (string, error) {
	p.refs = append(p.refs, ref)
	content, ok := p.contentByPath[path]
	if !ok {
		if p.missingErr != nil {
			return "", p.missingErr
		}
		return "", errors.New("file not found")
	}
	return content, nil
}

func TestProcessSyncJobAdditionalFiles(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)
	app.AdditionalFilePaths = []string{"conf/site.txt"}
	bundle, err := models.EncodeDeploymentFiles(models.DeploymentFiles{"conf/site.txt": []byte("old")})
	if err != nil {
		t.Fatal(err)
	}
	app.AdditionalFiles = bundle
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("AdditionalFilePaths", "AdditionalFiles").Updates(t.Context(), app); err != nil {
		t.Fatal(err)
	}

	stub := &stubDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = stub
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	provider := &fileSyncProvider{contentByPath: map[string]string{app.Path: compose, "conf/site.txt": "new"}}
	previousNotifier := sendApplicationSyncNotification
	var syncFailures int
	sendApplicationSyncNotification = func(id string, event models.NotificationEvent, _ notifications.MessageData, _ *zerolog.Logger) {
		if id == app.Id && event == models.NotificationEventSyncFailed {
			syncFailures++
		}
	}
	t.Cleanup(func() { sendApplicationSyncNotification = previousNotifier })
	nop := zerolog.Nop()
	job := syncJob{
		Application: app, Repository: repo, RepositoryProvider: provider,
		Commit: "files-changed", Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}
	processSyncJob(t.Context(), job, &nop)
	if !stub.called || len(provider.refs) != 2 || provider.refs[0] != job.Commit || provider.refs[1] != job.Commit {
		t.Fatalf("file-only commit: deploy called = %v, fetch refs = %v", stub.called, provider.refs)
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	files, err := models.DecodeDeploymentFiles(updated.AdditionalFiles)
	if err != nil || string(files["conf/site.txt"]) != "new" || updated.Commit != job.Commit {
		t.Fatalf("updated bundle = %v, commit = %q, error = %v", files, updated.Commit, err)
	}

	delete(provider.contentByPath, "conf/site.txt")
	job.Application, job.Commit, stub.called = updated, "file-removed", false
	processSyncJob(t.Context(), job, &nop)
	if stub.called {
		t.Fatal("deployed an incomplete bundle")
	}
	afterFailure, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if afterFailure.Commit != updated.Commit || afterFailure.AdditionalFiles != updated.AdditionalFiles ||
		afterFailure.LastSyncError == nil || !strings.Contains(*afterFailure.LastSyncError, "conf/site.txt") {
		t.Fatalf("missing file changed the bundle or failed to name the path: %+v", afterFailure)
	}
	processSyncJob(t.Context(), job, &nop)
	if syncFailures != 1 {
		t.Fatalf("polls with the same missing file sent %d notifications, want 1", syncFailures)
	}
	provider.missingErr = errors.New("repository unavailable")
	processSyncJob(t.Context(), job, &nop)
	if syncFailures != 2 {
		t.Fatalf("changed file fetch error sent %d total notifications, want 2", syncFailures)
	}
	// A missing file from the old selection must not mark a newer selection
	// as failed if the user changes the selection while the job is queued.
	cleared := ""
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("AdditionalFilePaths", "PendingFilesRevision", "SyncStatus", "LastSyncError").
		Updates(t.Context(), models.Application{
			AdditionalFilePaths: []string{"conf/new.txt"}, PendingFilesRevision: "new-selection",
			SyncStatus: models.Synced, LastSyncError: &cleared,
		}); err != nil {
		t.Fatal(err)
	}
	processSyncJob(t.Context(), job, &nop)
	current, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil || current.SyncStatus != models.Synced || current.LastSyncError == nil || *current.LastSyncError != "" {
		t.Fatalf("stale sync changed current status: %s, %v", current.SyncStatus, err)
	}
	if syncFailures != 2 {
		t.Fatalf("stale sync notified for a replaced file selection")
	}
}

func TestQueuedAndConcurrentSyncsOfSameCommit(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)
	job := syncJob{
		Application: app, Repository: repo, RepositoryProvider: &mockProvider{fileContent: compose},
		Commit: "target", Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryWebhook},
	}
	nop := zerolog.Nop()

	// Complete an overlapping job while the first job is fetching its files.
	overlapping := job
	overlapping.RepositoryProvider = &mockProvider{fileContent: compose, onGetFileContent: func() {
		processSyncJob(t.Context(), job, &nop)
	}}
	processSyncJob(t.Context(), overlapping, &nop)

	// A second job that was queued before either job ran also sees the
	// recorded commit and completes without treating it as a settings change.
	processSyncJob(t.Context(), job, &nop)

	// If another sync advanced the app, a queued version of an old branch
	// head cannot overwrite it. A job that still targets the head can proceed.
	stale := job
	stale.Commit = "old-target"
	stale.RepositoryProvider = &mockProvider{
		latestCommit: repositories.CommitInfo{Hash: job.Commit},
		onGetFileContent: func() {
			t.Fatal("fetched a superseded commit")
		},
	}
	processSyncJob(t.Context(), stale, &nop)
	newer := job
	newer.Commit = "new-target"
	newer.RepositoryProvider = &mockProvider{latestCommit: repositories.CommitInfo{Hash: newer.Commit}, fileContent: compose}
	processSyncJob(t.Context(), newer, &nop)

	events := loadAppEvents(t, app.Id)
	if len(events) != 4 {
		t.Fatalf("expected four sync events, got %d", len(events))
	}
	for _, event := range events {
		if event.Status != models.ApplicationEventNoChange {
			t.Errorf("same-commit sync recorded status %q, want no change", event.Status)
		}
	}
	current, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil || current.Commit != newer.Commit {
		t.Fatalf("sync did not record the current branch head: %s, %v", current.Commit, err)
	}
}

func TestProcessSyncJobDeploysPendingFileSelectionAtSameCommit(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)
	app.PendingFilesRevision = "deselected"
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("PendingFilesRevision").Updates(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	stub := &stubDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = stub
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })
	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application: app, Repository: repo, RepositoryProvider: &mockProvider{fileContent: compose},
		Commit: app.Commit, Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}, &nop)
	if !stub.called {
		t.Fatal("pending file selection did not deploy at the same commit")
	}
}

func TestPollRetriesFileRevisionAfterPendingDeploymentIsDiscarded(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	const compose = "services: {}\n"
	app := seedApp(t, repo.Id, agent.Id, compose)
	app.PendingFilesRevision = "pending"
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("PendingFilesRevision").Updates(t.Context(), app); err != nil {
		t.Fatal(err)
	}
	deployment := models.ApplicationDeployment{
		ApplicationId: app.Id,
		Status:        models.DeploymentPending,
		Commit:        app.Commit,
		FilesRevision: app.PendingFilesRevision,
		Images:        []models.DeployedImage{},
	}
	requestID := "undispatched"
	deployment.RequestId = &requestID
	if err := gorm.G[models.ApplicationDeployment](db.DB).Create(t.Context(), &deployment); err != nil {
		t.Fatal(err)
	}

	stub := &stubDeployer{}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = stub
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })
	job := syncJob{
		Application: app, Repository: repo, RepositoryProvider: &mockProvider{fileContent: compose},
		Commit: app.Commit, Origin: SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}
	nop := zerolog.Nop()
	processSyncJob(t.Context(), job, &nop)
	if stub.called {
		t.Fatal("poll replaced an in-flight deployment")
	}
	if _, err := deployments.Discard(t.Context(), app.Id, requestID); err != nil {
		t.Fatal(err)
	}
	processSyncJob(t.Context(), job, &nop)
	if !stub.called {
		t.Fatal("poll did not retry the pending file revision")
	}

	failed, err := deployments.Start(t.Context(), &app, compose, "failed")
	if err != nil {
		t.Fatal(err)
	}
	discarded, err := deployments.Fail(t.Context(), app.Id, "failed", agent.Id)
	if err != nil || discarded == nil || discarded.Id != failed.Id {
		t.Fatalf("record failed deployment: %v, %v", discarded, err)
	}
	stub.called = false
	events := len(loadAppEvents(t, app.Id))
	processSyncJob(t.Context(), job, &nop)
	if stub.called || len(loadAppEvents(t, app.Id)) != events {
		t.Fatal("poll retried a revision that the agent failed to deploy")
	}
	updated, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil || updated.PendingFilesRevision != app.PendingFilesRevision ||
		updated.FailedFilesRevision != app.PendingFilesRevision || updated.FailedFilesCommit != app.Commit {
		t.Fatalf("failed deployment lost the pending revision: %+v, %v", updated, err)
	}

	job.Origin.Source = models.ApplicationEventSourceManual
	processSyncJob(t.Context(), job, &nop)
	if !stub.called {
		t.Fatal("manual sync could not retry the failed file revision")
	}
	stub.called = false
	job.Origin.Source = models.ApplicationEventSourceRepositoryPolling
	job.Commit = "new-commit"
	processSyncJob(t.Context(), job, &nop)
	if !stub.called {
		t.Fatal("poll did not deploy the pending files at a new commit")
	}
}

type offlineDeferringDeployer struct {
	mu      sync.Mutex
	commits []string
	offline bool
}

func (d *offlineDeferringDeployer) TriggerApplicationDeploy(_ context.Context, app *models.Application, _ string, _ string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.commits = append(d.commits, app.Commit)
	return nil
}

func (d *offlineDeferringDeployer) TriggerApplicationDeployOrDefer(ctx context.Context, app *models.Application, composeFile, requestID string) error {
	d.mu.Lock()
	offline := d.offline
	d.commits = append(d.commits, app.Commit)
	d.mu.Unlock()
	if !offline {
		return nil
	}
	cleared := ""
	if _, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).
		Select("SyncStatus", "LastSyncError", "CatchUpPending").
		Updates(ctx, models.Application{SyncStatus: models.OutOfSync, LastSyncError: &cleared, CatchUpPending: true}); err != nil {
		return err
	}
	msg := application_deployer.DeferredOfflineMessage
	_, _ = applicationevents.Complete(ctx, requestID, app.Id, models.ApplicationEventDeferred, &msg)
	return application_deployer.ErrDeploymentDeferred
}

func (d *offlineDeferringDeployer) TriggerCatchUpDeploy(ctx context.Context, app *models.Application, composeFile, requestID string) error {
	return d.TriggerApplicationDeployOrDefer(ctx, app, composeFile, requestID)
}

func (d *offlineDeferringDeployer) TriggerRollback(context.Context, *models.Application, *models.ApplicationDeployment, string) error {
	return nil
}

func TestProcessSyncJob_OfflineDefersWithoutSyncFailedNotificationAndCoalesces(t *testing.T) {
	setupTestDB(t)
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services:\n  web:\n    image: nginx:1\n")

	deferrer := &offlineDeferringDeployer{offline: true}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = deferrer
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	var notified bool
	oldNotify := sendApplicationSyncNotification
	sendApplicationSyncNotification = func(string, models.NotificationEvent, notifications.MessageData, *zerolog.Logger) {
		notified = true
	}
	t.Cleanup(func() { sendApplicationSyncNotification = oldNotify })

	nop := zerolog.Nop()
	// Commit 1 arrives while agent is offline.
	processSyncJob(t.Context(), syncJob{
		Application:        app,
		Repository:         repo,
		RepositoryProvider: &mockProvider{fileContent: "services:\n  web:\n    image: nginx:2\n"},
		Commit:             "commit-2",
		CommitMessage:      "bump to v2",
		Origin:             SyncOrigin{Source: models.ApplicationEventSourceRepositoryWebhook},
	}, &nop)

	if notified {
		t.Fatal("deferred offline sync must not send a sync.failed notification")
	}
	stored, err := gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load app: %v", err)
	}
	if !stored.CatchUpPending || stored.SyncStatus != models.OutOfSync || stored.Commit != "commit-2" {
		t.Fatalf("unexpected app after offline sync: %+v", stored)
	}

	// Scheduled poll of the same deferred commit must not spam extra deferred events.
	eventsBeforePoll := len(loadAppEvents(t, app.Id))
	processSyncJob(t.Context(), syncJob{
		Application:        stored,
		Repository:         repo,
		RepositoryProvider: &mockProvider{fileContent: "services:\n  web:\n    image: nginx:2\n"},
		Commit:             "commit-2",
		Origin:             SyncOrigin{Source: models.ApplicationEventSourceRepositoryPolling},
	}, &nop)
	if len(loadAppEvents(t, app.Id)) != eventsBeforePoll {
		t.Fatal("poll of an already-deferred commit must not record a duplicate event")
	}

	// Commit 3 does not change compose, yet CatchUpPending=true must prevent marking Synced.
	processSyncJob(t.Context(), syncJob{
		Application:        stored,
		Repository:         repo,
		RepositoryProvider: &mockProvider{fileContent: "services:\n  web:\n    image: nginx:2\n"},
		Commit:             "commit-3",
		CommitMessage:      "readme tweak",
		Origin:             SyncOrigin{Source: models.ApplicationEventSourceRepositoryWebhook},
	}, &nop)
	stored, err = gorm.G[models.Application](db.DB).Where("id = ?", app.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load app after commit-3: %v", err)
	}
	if !stored.CatchUpPending || stored.SyncStatus == models.Synced || stored.Commit != "commit-3" {
		t.Fatalf("unchanged commit while CatchUpPending must stay pending/out_of_sync at commit-3, got %+v", stored)
	}
}

func TestProcessSyncJob_GitHubActionsDeferredReportsTriggerFailure(t *testing.T) {
	setupTestDB(t)
	if err := db.DB.AutoMigrate(&models.GitHubActionsTrigger{}, &models.GitHubActionsTriggerSkip{}); err != nil {
		t.Fatalf("migrate github actions triggers: %v", err)
	}
	repo := seedRepo(t)
	agent := seedAgent(t)
	app := seedApp(t, repo.Id, agent.Id, "services:\n  web:\n    image: nginx:1\n")

	trigger := models.GitHubActionsTrigger{
		RepositoryId:   repo.Id,
		Repository:     "owner/repo",
		RunId:          "run-42",
		SyncRepo:       true,
		ApplicationIds: []string{app.Id},
	}
	if err := db.DB.Create(&trigger).Error; err != nil {
		t.Fatalf("seed trigger: %v", err)
	}

	deferrer := &offlineDeferringDeployer{offline: true}
	oldDeployer := application_deployer.DefaultApplicationDeployer
	application_deployer.DefaultApplicationDeployer = deferrer
	t.Cleanup(func() { application_deployer.DefaultApplicationDeployer = oldDeployer })

	nop := zerolog.Nop()
	processSyncJob(t.Context(), syncJob{
		Application:        app,
		Repository:         repo,
		RepositoryProvider: &mockProvider{fileContent: "services:\n  web:\n    image: nginx:2\n"},
		Commit:             "commit-gh",
		CommitMessage:      "release from CI",
		Origin: SyncOrigin{
			Source:    models.ApplicationEventSourceGitHubActions,
			TriggerID: &trigger.Id,
		},
	}, &nop)

	result, err := githubactions.GetResult(t.Context(), trigger.Id, "owner/repo", "run-42")
	if err != nil {
		t.Fatalf("githubactions.GetResult: %v", err)
	}
	if result.Status != "failed" {
		t.Fatalf("trigger status = %q, want failed when deployment is deferred offline", result.Status)
	}
	if len(result.Applications) != 1 || result.Applications[0].Status != "failed" {
		t.Fatalf("unexpected application results: %+v", result.Applications)
	}
	if len(result.Applications[0].Events) != 1 || result.Applications[0].Events[0].Status != string(models.ApplicationEventDeferred) {
		t.Fatalf("expected deferred event in trigger result, got %+v", result.Applications[0].Events)
	}
}

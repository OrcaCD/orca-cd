package applications

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/composeconfig"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/repositories"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	hubws "github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SyncOrigin identifies what triggered a sync so history events can attribute it.
type SyncOrigin struct {
	Source      models.ApplicationEventSource
	ActorUserID *string
	ActorName   *string
	TriggerID   *string
	// WebhookImages limit an image pull to these images, e.g. the ones an
	// image pull webhook announced.
	WebhookImages []string
	// Services limit an image pull to these compose services, which it also
	// updates when their automatic updates are off.
	Services []string
}

type syncJob struct {
	Application        models.Application
	Repository         models.Repository
	RepositoryProvider repositories.Provider
	Commit             string
	CommitMessage      string
	Origin             SyncOrigin
}

func GetMatchingApplications(ctx context.Context, repository *models.Repository, branch string) ([]models.Application, error) {
	// GitHub Actions also uses these rows to trigger image pulls, which need
	// the release age and rollback settings, but no deployment contents.
	return gorm.G[models.Application](db.DB).
		Omit("compose_file", "previous_compose_file", "additional_files").
		Where("repository_id = ? AND branch = ?", repository.Id, branch).Find(ctx)
}

func GetAllApplicationsForRepo(ctx context.Context, repository *models.Repository) ([]models.Application, error) {
	// Queue only the source and revision state. Workers load the current
	// application and deployment files once they have fetched the new version.
	return gorm.G[models.Application](db.DB).
		Select("id", "repository_id", "agent_id", "branch", "path", "additional_file_paths",
			"commit", "pending_files_revision", "catch_up_pending", "failed_files_commit", "failed_files_revision").
		Where("repository_id = ?", repository.Id).Find(ctx)
}

var errSettingsChangedDuringSync = errors.New("application changed during sync; sync again to deploy the current settings")

var sendApplicationSyncNotification = notifications.SendForApplication

func processSyncJob(ctx context.Context, job syncJob, log *zerolog.Logger) {
	polling := job.Origin.Source == models.ApplicationEventSourceRepositoryPolling
	queued := job.Application
	// Never process a poll that was already up to date at queue time.
	if polling && pollAlreadyProcessed(&queued, job.Commit) {
		return
	}

	// Jobs can wait behind another sync of the same application. Use the
	// current deployment state while ensuring they still target the same source.
	current, err := syncSource(queued).
		Select("id", "name", "repository_id", "branch", "path", "agent_id", "commit", "additional_file_paths",
			"pending_files_revision", "catch_up_pending", "failed_files_commit", "failed_files_revision", "rolled_back_at",
			"auto_sync_paused", "compose_settings_disabled").
		First(ctx)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && !slices.Equal(current.AdditionalFilePaths, queued.AdditionalFilePaths)) {
		recordSyncFailure(ctx, &queued, job.Origin, job.Commit, job.CommitMessage, errSettingsChangedDuringSync.Error(), log)
		return
	}
	if err != nil {
		log.Error().Err(err).Str("applicationId", queued.Id).Msg("failed to load application for sync")
		recordSyncFailure(ctx, &queued, job.Origin, job.Commit, job.CommitMessage, "failed to load the application: "+err.Error(), log)
		return
	}
	current.Agent = queued.Agent
	current.Repository = queued.Repository
	job.Application = current

	// Scheduled polls are edge-triggered by commit. Reprocessing an already-recorded
	// commit could incorrectly clear a prior deployment failure without redeploying.
	// If another sync advanced the app while this poll was queued, the next
	// poll will resolve the branch head again.
	if polling && (current.Commit != queued.Commit || pollAlreadyProcessed(&current, job.Commit)) {
		return
	}
	if polling && current.PendingFilesRevision != "" {
		pending, err := gorm.G[models.ApplicationDeployment](db.DB).
			Where("application_id = ? AND status = ? AND files_revision = ?",
				job.Application.Id, models.DeploymentPending, job.Application.PendingFilesRevision).Count(ctx, "*")
		if err != nil {
			log.Error().Err(err).Str("applicationId", job.Application.Id).Msg("failed to check pending file deployment")
			return
		}
		if pending != 0 {
			return
		}
	}
	if skipAutoSyncAfterRollback(job) {
		log.Info().Str("applicationId", job.Application.Id).Str("commit", job.Commit).
			Msg("skipping automatic sync of rolled back application")
		recordTriggerSkip(ctx, job.Origin.TriggerID, job.Application.Id, models.ApplicationEventCommitSync, "automatic sync was skipped after rollback", log)
		return
	}
	if polling && rejectedConfigs.has(job.Application.Id, job.Commit) {
		return
	}

	// If another job recorded a different commit while this job was queued,
	// confirm that this job still targets the branch head before writing it.
	if current.Commit != queued.Commit && current.Commit != job.Commit {
		latest, err := job.RepositoryProvider.GetLatestCommit(ctx, &job.Repository, current.Branch)
		if err != nil {
			recordSyncFailure(ctx, &queued, job.Origin, job.Commit, job.CommitMessage, "failed to recheck the branch head: "+err.Error(), log)
			return
		}
		if latest.Hash != job.Commit {
			recordTriggerSkip(ctx, job.Origin.TriggerID, current.Id, models.ApplicationEventCommitSync, "another sync superseded the queued commit", log)
			return
		}
	}

	requestID := uuid.NewString()
	if _, err := applicationevents.Start(ctx, syncEventParams(job, &requestID)); err != nil {
		log.Error().Err(err).Str("applicationId", job.Application.Id).Msg("failed to record commit sync event")
	}

	source := syncSource(current).
		Where("\"commit\" = ? AND pending_files_revision = ? AND failed_files_commit = ? AND failed_files_revision = ?",
			current.Commit, current.PendingFilesRevision, current.FailedFilesCommit, current.FailedFilesRevision)
	content, err := job.RepositoryProvider.GetFileContent(ctx, &job.Repository, job.Commit, job.Application.Path)
	if err != nil {
		log.Error().Err(err).Str("applicationId", job.Application.Id).
			Msg("failed to fetch compose file during sync")
		failSyncJob(job.Application, log)
		completeSyncEvent(ctx, requestID, job.Application.Id, models.ApplicationEventFailed, "failed to fetch compose file: "+err.Error(), log)
		return
	}

	files, err := FetchAdditionalFiles(ctx, job.RepositoryProvider, &job.Repository, job.Commit, job.Application.Path, job.Application.AdditionalFilePaths)
	if err != nil {
		message := err.Error()
		log.Error().Err(err).Str("applicationId", job.Application.Id).Msg("failed to fetch additional files during sync")
		rows, updateErr := source.
			Where("(sync_status <> ? OR last_sync_error IS NULL OR last_sync_error <> ?)", models.OutOfSync, message).
			Updates(context.Background(), models.Application{SyncStatus: models.OutOfSync, LastSyncError: &message})
		if updateErr != nil {
			log.Error().Err(updateErr).Str("applicationId", job.Application.Id).Msg("failed to update application status")
		} else if rows != 0 {
			sse.PublishUpdate(sse.TopicApplications.For(job.Application.Id))
			sendApplicationSyncNotification(job.Application.Id, models.NotificationEventSyncFailed, notifications.MessageData{
				Message:     "Error: sync failed for " + job.Application.Name.String(),
				Application: job.Application.Name.String(),
				Commit:      utils.ShortCommit(job.Commit),
				Error:       message,
			}, log)
		}
		completeSyncEvent(ctx, requestID, job.Application.Id, models.ApplicationEventFailed, message, log)
		return
	}

	// Apply the Compose settings to the current application so edits made
	// while the job was queued are kept.
	current, err = source.First(ctx)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		completeSupersededSync(ctx, job, requestID, content, files, log)
		return
	}
	if err != nil {
		log.Error().Err(err).Str("applicationId", job.Application.Id).Msg("failed to load application during sync")
		failSyncJob(job.Application, log)
		completeSyncEvent(ctx, requestID, job.Application.Id, models.ApplicationEventFailed, "failed to load the application: "+err.Error(), log)
		return
	}
	cfg, err := composeconfig.ParseFor(&current, content)
	if err != nil {
		message := "invalid " + composeconfig.Key + " in the compose file: " + err.Error()
		log.Warn().Err(err).Str("applicationId", job.Application.Id).Msg("invalid compose settings during sync")
		rejectedConfigs.set(job.Application.Id, job.Commit)
		failSyncJobWithError(job.Application, message, log)
		completeSyncEvent(ctx, requestID, job.Application.Id, models.ApplicationEventFailed, message, log)
		return
	}
	rejectedConfigs.set(job.Application.Id, "")

	source = source.Where("compose_settings_disabled = ?", current.ComposeSettingsDisabled)
	current.Agent = job.Application.Agent
	current.Repository = job.Application.Repository
	app := &current
	disabledBefore := current.AutoUpdateDisabledServices
	settingColumns := cfg.Apply(app)
	source = keepAutoUpdates(source, disabledBefore, settingColumns)

	// Changes to x-orcacd alone can be applied without deploying when the
	// current deployment succeeded and the additional files are up to date.
	previousCompose := app.ComposeFile.String()
	composeChanged := content != previousCompose
	fileContentsChanged := files != app.AdditionalFiles
	canSkipDeploy := !fileContentsChanged && app.PendingFilesRevision == "" && !app.CatchUpPending && app.RolledBackAt == nil &&
		(!composeChanged || (app.SyncStatus == models.Synced && composeconfig.SameWithoutConfig(content, previousCompose)))
	if canSkipDeploy {
		now := time.Now()
		// Non-nil pointer to "" clears any previous error (GORM skips only nil pointers).
		cleared := ""
		origin := job.Origin.Source
		app.SyncStatus = models.Synced
		app.Commit = job.Commit
		app.CommitMessage = job.CommitMessage
		app.LastSyncedAt = &now
		app.LastSyncError = &cleared
		app.LastSyncSource = &origin
		columns := []string{"SyncStatus", "Commit", "CommitMessage", "LastSyncedAt", "LastSyncError", "LastSyncSource"}
		if composeChanged {
			app.PreviousComposeFile = app.ComposeFile
			app.ComposeFile = crypto.EncryptedString(content)
			columns = append(columns, "ComposeFile", "PreviousComposeFile")
		}
		if err := saveApplication(ctx, source, app, append(columns, settingColumns...), log); err != nil {
			if errors.Is(err, errSettingsChangedDuringSync) {
				completeSupersededSync(ctx, job, requestID, content, files, log)
				return
			}
			completeSyncEvent(ctx, requestID, app.Id, models.ApplicationEventFailed, "failed to persist application sync status: "+err.Error(), log)
			return
		}
		if len(settingColumns) > 0 {
			hubws.SendAgentSettings(ctx, app.AgentId, log)
		}
		if composeconfig.ReleaseAgeChanged(settingColumns) {
			RecheckWaitingImages(ctx, app.Id)
		}
		completeSyncEvent(ctx, requestID, app.Id, models.ApplicationEventNoChange, "", log)
		return
	}

	deployer := application_deployer.DefaultApplicationDeployer
	if deployer == nil {
		log.Error().Str("applicationId", job.Application.Id).Msg("application deployer not initialized")
		failSyncJob(job.Application, log)
		completeSyncEvent(ctx, requestID, job.Application.Id, models.ApplicationEventFailed, "application deployer not initialized", log)
		return
	}

	app.Commit = job.Commit
	app.CommitMessage = job.CommitMessage
	app.AdditionalFiles = files
	columns := []string{"Commit", "CommitMessage", "AdditionalFiles"}
	if fileContentsChanged {
		app.PendingFilesRevision = uuid.NewString()
		columns = append(columns, "PendingFilesRevision")
	}
	if composeChanged {
		app.PreviousComposeFile = app.ComposeFile
		app.ComposeFile = crypto.EncryptedString(content)
		app.Warnings = "[]"
		columns = append(columns, "ComposeFile", "PreviousComposeFile", "Warnings")
	}
	// Serialize saving and dispatching against concurrent reconnect catch-up so
	// an older catch-up snapshot cannot overwrite a newer synced revision.
	unlock := DefaultCatchUp.LockApplication(app.Id)

	// Save the bundle and the settings it supplies before deploying.
	if err := saveApplication(ctx, source, app, append(columns, settingColumns...), log); err != nil {
		unlock()
		if errors.Is(err, errSettingsChangedDuringSync) {
			completeSupersededSync(ctx, job, requestID, content, files, log)
			return
		}
		failSyncJob(*app, log)
		completeSyncEvent(ctx, requestID, app.Id, models.ApplicationEventFailed, "failed to persist application files: "+err.Error(), log)
		return
	}
	if len(settingColumns) > 0 {
		hubws.SendAgentSettings(ctx, app.AgentId, log)
	}

	// The deployer completes the event on dispatch failure or deferral; the
	// Agent's deploy result completes it otherwise, so this path does not write
	// a final status.
	err = application_deployer.TriggerOrDefer(context.Background(), deployer, app, content, requestID)
	unlock()
	if err != nil {
		if errors.Is(err, application_deployer.ErrDeploymentDeferred) {
			log.Info().Str("applicationId", app.Id).Msg("agent is offline; deferred deployment for catch-up on reconnect")
			DefaultCatchUp.ScheduleIfReady(app.AgentId)
			return
		}
		log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to trigger application deploy")
		failSyncJob(*app, log)
	}
}

// keepAutoUpdates makes a sync that writes the services without automatic
// image updates fail when a request changed them meanwhile, instead of
// overwriting that change.
func keepAutoUpdates(source gorm.ChainInterface[models.Application], before []string, columns []string) gorm.ChainInterface[models.Application] {
	if !slices.Contains(columns, "AutoUpdateDisabledServices") {
		return source
	}
	if before == nil {
		before = []string{}
	}
	stored, _ := json.Marshal(before)
	return source.Where("auto_update_disabled_services = ?", string(stored))
}

func syncSource(app models.Application) gorm.ChainInterface[models.Application] {
	return gorm.G[models.Application](db.DB).
		Where("id = ? AND repository_id = ? AND branch = ? AND path = ? AND agent_id = ?",
			app.Id, app.RepositoryId, app.Branch, app.Path, app.AgentId)
}

// A recorded commit is only reconsidered by a poll while it has a pending
// file revision that is neither already waiting for reconnect catch-up nor
// failed on the agent.
func pollAlreadyProcessed(app *models.Application, commit string) bool {
	return app.Commit == commit && (app.CatchUpPending || app.PendingFilesRevision == "" ||
		(app.FailedFilesCommit == commit && app.FailedFilesRevision == app.PendingFilesRevision))
}

// A competing sync may already have saved the same files at this commit.
// In that case the losing job has nothing to deploy or mark as failed.
func completeSupersededSync(ctx context.Context, job syncJob, requestID, compose string, files crypto.EncryptedBlob, log *zerolog.Logger) {
	current, err := syncSource(job.Application).Where("\"commit\" = ?", job.Commit).First(ctx)
	if err == nil && slices.Equal(current.AdditionalFilePaths, job.Application.AdditionalFilePaths) &&
		current.ComposeSettingsDisabled == job.Application.ComposeSettingsDisabled &&
		current.ComposeFile.String() == compose && current.AdditionalFiles == files {
		completeSyncEvent(ctx, requestID, job.Application.Id, models.ApplicationEventNoChange, "", log)
		return
	}
	completeSyncEvent(ctx, requestID, job.Application.Id, models.ApplicationEventFailed, errSettingsChangedDuringSync.Error(), log)
}

// skipAutoSyncAfterRollback reports whether an automatic sync must not deploy
// a rolled back application: while auto-sync is paused not at all, otherwise
// not the commit it was rolled back from, which would fail again.
func skipAutoSyncAfterRollback(job syncJob) bool {
	app := job.Application
	if app.RolledBackAt == nil || !job.Origin.Source.IsAutomatic() {
		return false
	}
	return app.AutoSyncPaused || job.Commit == app.Commit
}

func syncEventParams(job syncJob, requestID *string) applicationevents.Params {
	params := applicationevents.Params{
		ApplicationID: job.Application.Id,
		RequestID:     requestID,
		TriggerID:     job.Origin.TriggerID,
		Type:          models.ApplicationEventCommitSync,
		Source:        job.Origin.Source,
		ActorUserID:   job.Origin.ActorUserID,
		ActorName:     job.Origin.ActorName,
	}
	if job.Commit != "" {
		commit := job.Commit
		params.CommitHash = &commit
	}
	if job.CommitMessage != "" {
		message := job.CommitMessage
		params.CommitMessage = &message
	}
	return params
}

func completeSyncEvent(ctx context.Context, requestID, applicationID string, status models.ApplicationEventStatus, errorMessage string, log *zerolog.Logger) {
	if requestID == "" {
		return
	}
	var errPtr *string
	if errorMessage != "" {
		errPtr = &errorMessage
	}
	eventCtx, cancel := applicationEventWriteContext(ctx)
	defer cancel()
	if _, err := applicationevents.Complete(eventCtx, requestID, applicationID, status, errPtr); err != nil {
		log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to complete commit sync event")
	}
}

// recordSyncFailure writes a completed failed history event for an application
// whose sync failed before its job could run (resolver, queue, or dispatch setup).
func recordSyncFailure(ctx context.Context, application *models.Application, origin SyncOrigin, commit, commitMessage, errorMessage string, log *zerolog.Logger) {
	// Mirror the processSyncJob skip: a scheduled poll for the already-recorded
	// commit would have been dropped silently, so its queue failure is not recorded.
	if origin.Source == models.ApplicationEventSourceRepositoryPolling && commit != "" && pollAlreadyProcessed(application, commit) {
		return
	}
	params := applicationevents.Params{
		ApplicationID: application.Id,
		TriggerID:     origin.TriggerID,
		Type:          models.ApplicationEventCommitSync,
		Source:        origin.Source,
		ActorUserID:   origin.ActorUserID,
		ActorName:     origin.ActorName,
	}
	if commit != "" {
		params.CommitHash = &commit
	}
	if commitMessage != "" {
		params.CommitMessage = &commitMessage
	}
	eventCtx, cancel := applicationEventWriteContext(ctx)
	defer cancel()
	if _, err := applicationevents.RecordCompleted(eventCtx, params, models.ApplicationEventFailed, &errorMessage); err != nil {
		log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to record sync failure event")
	}
}

// RecordTriggerSkip records that a GitHub Actions trigger skipped an operation
// of the application, so its result doesn't wait for it.
func RecordTriggerSkip(ctx context.Context, triggerID *string, applicationID string, operation models.ApplicationEventType, reason string) {
	recordTriggerSkip(ctx, triggerID, applicationID, operation, reason, &Log)
}

func recordTriggerSkip(ctx context.Context, triggerID *string, applicationID string, operation models.ApplicationEventType, reason string, log *zerolog.Logger) {
	if triggerID == nil {
		return
	}
	eventCtx, cancel := applicationEventWriteContext(ctx)
	defer cancel()
	skip := models.GitHubActionsTriggerSkip{
		TriggerId: *triggerID, ApplicationId: applicationID, Type: operation, Reason: reason,
	}
	if err := gorm.G[models.GitHubActionsTriggerSkip](db.DB, clause.OnConflict{DoNothing: true}).Create(eventCtx, &skip); err != nil {
		log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to record skipped GitHub Actions operation")
	}
}

func applicationEventWriteContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
}

func updateApplicationStatus(ctx context.Context, applicationID string, updates models.Application, log *zerolog.Logger) error {
	_, err := gorm.G[models.Application](db.DB).
		Where("id = ?", applicationID).
		Updates(ctx, updates)
	if err != nil {
		log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to update application status")
	}
	sse.PublishUpdate(sse.TopicApplications.For(applicationID))
	return err
}

// saveApplication saves the columns of the application, which always
// include the settings that come from x-orcacd.
func saveApplication(ctx context.Context, source gorm.ChainInterface[models.Application], application *models.Application, columns []string, log *zerolog.Logger) error {
	columns = append(columns, "ManagedSettings")
	rows, err := source.
		Select(columns[0], toAny(columns[1:])...).
		Updates(context.WithoutCancel(ctx), *application)
	if err != nil {
		log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to save application")
		return err
	}
	if rows == 0 {
		return errSettingsChangedDuringSync
	}
	sse.PublishUpdate(sse.TopicApplications.For(application.Id))
	return nil
}

func toAny(values []string) []any {
	result := make([]any, len(values))
	for i, value := range values {
		result[i] = value
	}
	return result
}

// rejectedConfigs remembers the commit whose x-orcacd was invalid per
// application, so polls of that commit don't record the failure again.
var rejectedConfigs = rejectedConfigCommits{byApp: map[string]string{}}

type rejectedConfigCommits struct {
	sync.Mutex
	byApp map[string]string
}

func (r *rejectedConfigCommits) has(applicationID, commit string) bool {
	r.Lock()
	defer r.Unlock()
	return commit != "" && r.byApp[applicationID] == commit
}

// set remembers the commit, an empty one forgets it.
func (r *rejectedConfigCommits) set(applicationID, commit string) {
	r.Lock()
	defer r.Unlock()
	if commit == "" {
		delete(r.byApp, applicationID)
	} else {
		r.byApp[applicationID] = commit
	}
}

func failSyncJobWithError(application models.Application, message string, log *zerolog.Logger) {
	_ = updateApplicationStatus(context.Background(), application.Id, models.Application{
		SyncStatus:    models.OutOfSync,
		LastSyncError: &message,
	}, log)
	notifications.SendForApplication(application.Id, models.NotificationEventSyncFailed, notifications.MessageData{
		Message:     "Error: sync failed for " + application.Name.String() + ": " + message,
		Application: application.Name.String(),
		Commit:      utils.ShortCommit(application.Commit),
		Error:       message,
	}, log)
}

func failSyncJob(application models.Application, log *zerolog.Logger) {
	_ = updateApplicationStatus(context.Background(), application.Id, models.Application{
		SyncStatus: models.OutOfSync,
	}, log)
	notifications.SendForApplication(application.Id, models.NotificationEventSyncFailed, notifications.MessageData{
		Message:     "Error: sync failed for " + application.Name.String(),
		Application: application.Name.String(),
		Commit:      utils.ShortCommit(application.Commit),
		Error:       "sync failed",
	}, log)
}

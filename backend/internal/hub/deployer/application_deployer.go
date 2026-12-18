package application_deployer

import (
	"context"
	"errors"
	"fmt"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/deployfiles"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// messageSender sends a message to an agent. *websocket.Hub satisfies it; tests
// pass a mock so the deployer can be exercised without a real hub or agent.
type messageSender interface {
	Send(agentID string, msg *messages.ServerMessage) bool
	SendWithCapability(agentID string, msg *messages.ServerMessage, capability string) (sent, unsupported bool)
}

// deployStatusSender is optionally implemented by messageSender to distinguish
// a disconnected agent from a full send buffer on a connected agent.
type deployStatusSender interface {
	SendStatus(agentID string, msg *messages.ServerMessage, capability string) (sent, offline, unsupported bool)
}

// ApplicationDeploymentManager dispatches a deploy to an agent. It is an interface
// so route handlers can be tested with a stub.
type ApplicationDeploymentManager interface {
	TriggerApplicationDeploy(ctx context.Context, app *models.Application, composeFile, requestID string) error
	TriggerRollback(ctx context.Context, app *models.Application, target *models.ApplicationDeployment, requestID string) error
}

// CatchUpDeploymentManager is optionally implemented by deployers that can
// defer an offline deployment for automatic catch-up on agent reconnect and
// dispatch catch-up deployments conditionally against the current DB revision.
type CatchUpDeploymentManager interface {
	TriggerApplicationDeployOrDefer(ctx context.Context, app *models.Application, composeFile, requestID string) error
	TriggerCatchUpDeploy(ctx context.Context, app *models.Application, composeFile, requestID string) error
}

// TriggerOrDefer dispatches a deployment with manager, deferring it for
// automatic catch-up on reconnect when manager supports it.
func TriggerOrDefer(ctx context.Context, manager ApplicationDeploymentManager, app *models.Application, composeFile, requestID string) error {
	if deferrer, ok := manager.(CatchUpDeploymentManager); ok {
		return deferrer.TriggerApplicationDeployOrDefer(ctx, app, composeFile, requestID)
	}
	return manager.TriggerApplicationDeploy(ctx, app, composeFile, requestID)
}

// TriggerCatchUp dispatches a catch-up deployment conditionally, aborting with
// deployments.ErrStaleSnapshot if the application changed before dispatch.
func TriggerCatchUp(ctx context.Context, manager ApplicationDeploymentManager, app *models.Application, composeFile, requestID string) error {
	if catchUp, ok := manager.(CatchUpDeploymentManager); ok {
		return catchUp.TriggerCatchUpDeploy(ctx, app, composeFile, requestID)
	}
	return manager.TriggerApplicationDeploy(ctx, app, composeFile, requestID)
}

type ApplicationDeployer struct {
	hub messageSender
	log *zerolog.Logger
}

func NewApplicationDeployer(hub messageSender, log *zerolog.Logger) *ApplicationDeployer {
	return &ApplicationDeployer{
		hub: hub,
		log: log,
	}
}

var DefaultApplicationDeployer ApplicationDeploymentManager

// ErrAgentOffline is returned when a deploy cannot be dispatched because the
// agent is not connected.
var ErrAgentOffline = errors.New("agent is not connected")

// ErrSendBufferFull is returned when a connected agent's outbound message queue
// is full and cannot accept another deploy right now.
var ErrSendBufferFull = errors.New("agent send buffer is full")

// ErrDeploymentDeferred is returned when an offline deploy was persisted for
// automatic catch-up once the agent reconnects.
var ErrDeploymentDeferred = errors.New("agent is offline; deployment deferred for catch-up")

// DeferredOfflineMessage explains why a deployment event was deferred while its
// agent was offline.
const DeferredOfflineMessage = "agent is offline; queued for automatic catch-up on reconnect"

// ErrAgentFileSyncUnsupported is returned when the connected agent must be
// upgraded before it can apply a deployment's managed files.
var ErrAgentFileSyncUnsupported = errors.New("upgrade the agent to deploy additional files")

// RequiresFileSync reports whether deploying app requires an agent advertising
// the deployment-files capability.
func RequiresFileSync(ctx context.Context, app *models.Application) (bool, error) {
	_, required, err := deploymentFiles(ctx, app, app.AdditionalFiles)
	return required, err
}

func (d *ApplicationDeployer) TriggerApplicationDeploy(ctx context.Context, app *models.Application, composeFile, requestID string) error {
	return d.triggerApplicationDeploy(ctx, app, composeFile, requestID, false, false)
}

func (d *ApplicationDeployer) TriggerApplicationDeployOrDefer(ctx context.Context, app *models.Application, composeFile, requestID string) error {
	return d.triggerApplicationDeploy(ctx, app, composeFile, requestID, true, false)
}

func (d *ApplicationDeployer) TriggerCatchUpDeploy(ctx context.Context, app *models.Application, composeFile, requestID string) error {
	return d.triggerApplicationDeploy(ctx, app, composeFile, requestID, true, true)
}

func (d *ApplicationDeployer) triggerApplicationDeploy(ctx context.Context, app *models.Application, composeFile, requestID string, deferOnOffline, verifyCurrent bool) error {
	files, required, err := deploymentFiles(ctx, app, app.AdditionalFiles)
	if err != nil {
		d.recordDispatchFailure(ctx, app, requestID, err.Error())
		return err
	}
	if verifyCurrent {
		_, err = deployments.StartIfCurrent(ctx, app, composeFile, requestID)
		if errors.Is(err, deployments.ErrStaleSnapshot) {
			return err
		}
		if err != nil {
			d.log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to record catch-up deployment")
			d.recordDispatchFailure(ctx, app, requestID, "could not record deployment snapshot")
			return err
		}
	} else if _, err := deployments.Start(ctx, app, composeFile, requestID); err != nil {
		d.log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to record deployment")
		// A Compose-only deployment can still run without a rollback snapshot.
		if required || app.PendingFilesRevision != "" {
			d.recordDispatchFailure(ctx, app, requestID, "could not record deployment files for rollback")
			return err
		}
	}

	err = d.dispatch(ctx, app, true, required, deferOnOffline, false, &messages.DeployRequest{
		RequestId:       requestID,
		ApplicationId:   app.Id,
		ApplicationName: app.Name.String(),
		ComposeFile:     composeFile,
		AdditionalFiles: files,
		DeleteOldImages: app.DeleteOldImages,
		ImageRetention:  ImageRetention(ctx, app, d.log),
	})
	if errors.Is(err, ErrAgentOffline) || errors.Is(err, ErrSendBufferFull) ||
		errors.Is(err, ErrDeploymentDeferred) || errors.Is(err, ErrAgentFileSyncUnsupported) {
		if _, discardErr := deployments.Discard(ctx, app.Id, requestID); discardErr != nil {
			d.log.Error().Err(discardErr).Str("applicationId", app.Id).Msg("failed to discard undispatched deployment")
		}
	}

	return err
}

// TriggerRollback deploys the Compose file, additional files, and exact images
// of an earlier deployment again.
func (d *ApplicationDeployer) TriggerRollback(ctx context.Context, app *models.Application, target *models.ApplicationDeployment, requestID string) error {
	files, required, err := deploymentFiles(ctx, app, target.AdditionalFiles)
	if err != nil {
		d.completeFailedEvent(ctx, requestID, app.Id, err.Error())
		return err
	}
	if err := deployments.Supersede(ctx, app.Id); err != nil {
		d.log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to end the health check of the replaced deployment")
	}
	if err := deployments.DiscardPendingForApplication(ctx, app.Id); err != nil {
		d.log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to discard pending deployments before rollback")
	}
	// The error of the deployment that is rolled back stays, so the rolled
	// back application shows why. Clear any pending catch-up intent so a
	// future reconnect does not undo the rollback.
	return d.dispatch(ctx, app, false, required, false, true, &messages.DeployRequest{
		RequestId:       requestID,
		ApplicationId:   app.Id,
		ApplicationName: app.Name.String(),
		ComposeFile:     target.ComposeFile.String(),
		AdditionalFiles: files,
		DeleteOldImages: app.DeleteOldImages,
		PinnedImages:    deployments.ToServiceImages(target.Images),
		ImageRetention:  ImageRetention(ctx, app, d.log),
	})
}

func deploymentFiles(ctx context.Context, app *models.Application, stored crypto.EncryptedBlob) (*messages.DeploymentFiles, bool, error) {
	files, err := models.DecodeDeploymentFiles(stored)
	if err != nil {
		return nil, false, err
	}
	required := len(files) != 0 || app.AdditionalFiles != ""
	if !required && app.CurrentDeploymentId != nil {
		count, err := gorm.G[models.ApplicationDeployment](db.DB).
			Where("id = ? AND application_id = ? AND length(additional_files) > 0", *app.CurrentDeploymentId, app.Id).
			Count(ctx, "*")
		if err != nil {
			return nil, false, fmt.Errorf("check current deployment files: %w", err)
		}
		required = count != 0
	}
	return &messages.DeploymentFiles{Files: files}, required, nil
}

// ImageRetention keeps the images a rollback needs when old images are
// deleted. Without it the agent deletes them, and a rollback pulls them again.
func ImageRetention(ctx context.Context, app *models.Application, log *zerolog.Logger) *messages.ImageRetention {
	retention, err := deployments.ImageRetention(ctx, app)
	if err != nil {
		log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to determine images to keep for rollbacks")
	}
	return retention
}

func (d *ApplicationDeployer) dispatch(ctx context.Context, app *models.Application, clearError, requireFiles, deferOnOffline, clearCatchUp bool, req *messages.DeployRequest) error {
	msg := &messages.ServerMessage{
		Payload: &messages.ServerMessage_DeployRequest{
			DeployRequest: req,
		},
	}

	var sent, offline, unsupported bool
	if statusSender, ok := d.hub.(deployStatusSender); ok {
		capability := ""
		if requireFiles {
			capability = deployfiles.Capability
		}
		sent, offline, unsupported = statusSender.SendStatus(app.AgentId, msg, capability)
	} else {
		if requireFiles {
			sent, unsupported = d.hub.SendWithCapability(app.AgentId, msg, deployfiles.Capability)
		} else {
			sent = d.hub.Send(app.AgentId, msg)
		}
		offline = !sent && !unsupported
	}
	if unsupported {
		d.recordDispatchFailure(ctx, app, req.RequestId, ErrAgentFileSyncUnsupported.Error())
		return ErrAgentFileSyncUnsupported
	}
	if !sent {
		if !offline {
			d.recordDispatchFailure(ctx, app, req.RequestId, ErrSendBufferFull.Error())
			return ErrSendBufferFull
		}
		if deferOnOffline {
			d.recordDeferredDispatch(ctx, app, req.RequestId, DeferredOfflineMessage)
			return ErrDeploymentDeferred
		}
		d.recordDispatchFailure(ctx, app, req.RequestId, "could not connect to agent: "+app.Agent.Name.String())
		return ErrAgentOffline
	}

	if err := markDeploymentInProgress(ctx, app.Id, clearError, clearCatchUp, d.log); err != nil {
		d.completeFailedEvent(ctx, req.RequestId, app.Id, fmt.Sprintf("failed to mark deployment in progress: %v", err))
		return err
	}
	return nil
}

func (d *ApplicationDeployer) recordDeferredDispatch(ctx context.Context, app *models.Application, requestID, message string) {
	cleared := ""
	_, err := gorm.G[models.Application](db.DB).
		Where("id = ?", app.Id).
		Select("SyncStatus", "HealthStatus", "LastSyncError", "CatchUpPending").
		Updates(ctx, models.Application{
			SyncStatus:     models.OutOfSync,
			HealthStatus:   models.UnknownHealth,
			LastSyncError:  &cleared,
			CatchUpPending: true,
		})
	if err != nil {
		d.log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to mark application deferred for catch-up")
	}
	sse.PublishUpdate(sse.TopicApplications.For(app.Id))
	d.completeEvent(ctx, requestID, app.Id, models.ApplicationEventDeferred, message)
}

func (d *ApplicationDeployer) recordDispatchFailure(ctx context.Context, app *models.Application, requestID, message string) {
	UpdateApplicationStatus(ctx, app.Id, models.Application{
		SyncStatus:    models.OutOfSync,
		HealthStatus:  models.UnknownHealth,
		LastSyncError: &message,
	}, d.log)
	d.completeFailedEvent(ctx, requestID, app.Id, message)
}

func (d *ApplicationDeployer) completeFailedEvent(ctx context.Context, requestID, applicationID, message string) {
	d.completeEvent(ctx, requestID, applicationID, models.ApplicationEventFailed, message)
}

func (d *ApplicationDeployer) completeEvent(ctx context.Context, requestID, applicationID string, status models.ApplicationEventStatus, message string) {
	matched, err := applicationevents.Complete(ctx, requestID, applicationID, status, &message)
	if err != nil {
		d.log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to complete application event")
	} else if !matched {
		d.log.Debug().Str("applicationId", applicationID).Str("requestId", requestID).Msg("no running application event matched deploy outcome")
	}
}

// UpdateApplicationStatus writes nonzero status fields and notifies subscribers.
func UpdateApplicationStatus(ctx context.Context, applicationID string, updates models.Application, log *zerolog.Logger) {
	_, err := gorm.G[models.Application](db.DB).
		Where("id = ?", applicationID).
		Updates(ctx, updates)
	if err != nil {
		log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to update application status")
	}
	sse.PublishUpdate(sse.TopicApplications.For(applicationID))
}

func markDeploymentInProgress(ctx context.Context, applicationID string, clearError, clearCatchUp bool, log *zerolog.Logger) error {
	updates := models.Application{
		SyncStatus:   models.Syncing,
		HealthStatus: models.UnknownHealth,
	}
	columns := []any{"HealthStatus"}
	if clearError {
		// Non-nil pointer to "" forces the write.
		cleared := ""
		updates.LastSyncError = &cleared
		columns = append(columns, "LastSyncError")
	}
	if clearCatchUp {
		updates.CatchUpPending = false
		columns = append(columns, "CatchUpPending")
	}
	_, err := gorm.G[models.Application](db.DB).
		Where("id = ?", applicationID).
		Select("SyncStatus", columns...).
		Updates(ctx, updates)
	if err != nil {
		log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to update application status")
	}
	sse.PublishUpdate(sse.TopicApplications.For(applicationID))
	return err
}

package applications

import (
	"context"
	"errors"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/releaseage"
	hubws "github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/google/uuid"
)

// ErrAgentSelectiveImageUpdatesUnsupported is returned for an image pull that
// names services, or of an application with services without automatic
// updates, when its connected agent would update every service.
var ErrAgentSelectiveImageUpdatesUnsupported = errors.New("upgrade the agent to update the images of single services or leave services without automatic image updates")

// CheckImagePull returns ErrAgentSelectiveImageUpdatesUnsupported when the
// agent of the application can't run an image pull of services, or one that
// leaves its services without automatic updates as they are.
func CheckImagePull(app *models.Application, services []string) error {
	if hubws.DefaultHub == nil || (len(services) == 0 && len(app.AutoUpdateDisabledServices) == 0) {
		return nil
	}
	if hubws.DefaultHub.LacksCapability(app.AgentId, hubws.CapabilitySelectiveImageUpdates) {
		return ErrAgentSelectiveImageUpdatesUnsupported
	}
	return nil
}

// TriggerImagePull sends a PullImagesRequest to the agent for the given application
// and records a correlated image_update history event for the explicit trigger.
// Rolled back applications are skipped and reported as accepted.
// Returns false if the hub is not initialized, the agent is not connected, or the send buffer is full.
// Triggers that may arrive in bursts should go through ScheduleImagePull instead.
func TriggerImagePull(app *models.Application, origin SyncOrigin) bool {
	// This pull supersedes a debounced one queued for the same application.
	DefaultImagePullDebouncer.Cancel(app.Id)
	return triggerImagePull(app, origin)
}

// triggerImagePull is TriggerImagePull for a debounced pull, which leaves the
// pulls queued after it.
func triggerImagePull(app *models.Application, origin SyncOrigin) bool {
	// A rolled back application runs pinned images. Pulling would replace them
	// with the latest ones, so updates wait until it is deployed again.
	if app.RolledBackAt != nil {
		Log.Info().Str("applicationId", app.Id).Msg("skipping image pull of rolled back application")
		recordTriggerSkip(context.Background(), origin.TriggerID, app.Id, models.ApplicationEventImageUpdate, "image pull was skipped to keep rolled back images pinned", &Log)
		return true
	}

	ctx := context.Background()
	requestID := uuid.NewString()
	if _, err := applicationevents.Start(ctx, applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		TriggerID:     origin.TriggerID,
		Type:          models.ApplicationEventImageUpdate,
		Source:        origin.Source,
		ActorUserID:   origin.ActorUserID,
		ActorName:     origin.ActorName,
	}); err != nil {
		Log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to record image update event")
	}

	if hubws.DefaultHub == nil {
		failImagePullEvent(ctx, requestID, app.Id, "hub not initialized")
		return false
	}
	if err := CheckImagePull(app, origin.Services); err != nil {
		failImagePullEvent(ctx, requestID, app.Id, err.Error())
		return false
	}
	// Without the global settings the pull would skip the release age.
	global, err := releaseage.Global(ctx)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to load the global release age settings")
		failImagePullEvent(ctx, requestID, app.Id, "failed to load the release age settings")
		return false
	}
	sent := hubws.DefaultHub.Send(app.AgentId, &messages.ServerMessage{
		Payload: &messages.ServerMessage_PullImagesRequest{
			PullImagesRequest: &messages.PullImagesRequest{
				RequestId:       requestID,
				ApplicationId:   app.Id,
				ApplicationName: app.Name.String(),
				DeleteOldImages: app.DeleteOldImages,
				ImageRetention:  imageRetention(ctx, app),
				ReleaseAge:      releaseage.Policy(app, global),
				WebhookImages:   origin.WebhookImages,
				Services:        origin.Services,
			},
		},
	})
	if !sent {
		failImagePullEvent(ctx, requestID, app.Id, "agent is not connected")
		return false
	}

	// Image-only updates redeploy affected services just like compose updates do.
	// Persist the in-progress state and notify the UI after the request is accepted.
	cleared := ""
	_ = updateApplicationStatus(ctx, app.Id, models.Application{
		SyncStatus:    models.Syncing,
		HealthStatus:  models.UnknownHealth,
		LastSyncError: &cleared,
	}, &Log)
	return true
}

// imageRetention keeps the images a rollback needs when old images are
// deleted. Without it the agent deletes them, and a rollback pulls them again.
func imageRetention(ctx context.Context, app *models.Application) *messages.ImageRetention {
	retention, err := deployments.ImageRetention(ctx, app)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to determine images to keep for rollbacks")
	}
	return retention
}

func failImagePullEvent(ctx context.Context, requestID, applicationID, message string) {
	if _, err := applicationevents.Complete(ctx, requestID, applicationID, models.ApplicationEventFailed, &message); err != nil {
		Log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to complete image update event")
	}
}

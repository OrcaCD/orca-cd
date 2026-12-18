package websocket

import (
	"context"
	"strings"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/deployments"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/google/uuid"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

func handlePullImagesResult(parent context.Context, client *Client, r *messages.PullImagesResult, log *zerolog.Logger) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	app, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND agent_id = ?", r.ApplicationId, client.Id).
		First(ctx)
	if err != nil {
		log.Error().Err(err).
			Str("client", client.Id).
			Str("application_id", r.ApplicationId).
			Msg("failed to retrieve application after image poll")
		return
	}

	if isRepeatedPeriodicFailure(ctx, r, app.SyncStatus) {
		log.Debug().
			Str("client", client.Id).
			Str("application_id", r.ApplicationId).
			Msg("ignoring repeated periodic image poll failure")
		return
	}

	updates := models.Application{}
	if r.Success {
		now := time.Now()
		source := eventSource(ctx, r.RequestId, r.ApplicationId, models.ApplicationEventSourceImagePolling, log)
		updates.LastSyncedAt = &now
		updates.LastSyncSource = &source
		updates.SyncStatus = models.Synced
	} else {
		log.Error().
			Str("client", client.Id).
			Str("application_id", r.ApplicationId).
			Str("error", r.ErrorMessage).
			Msg("image poll failed")
		updates.SyncStatus = models.OutOfSync
	}

	// A result that was already underway when the application was rolled back
	// must not mark it as synced with Git again.
	rolledBack := app.RolledBackAt != nil
	if rolledBack {
		updates.SyncStatus = ""
	}
	if _, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND agent_id = ?", r.ApplicationId, client.Id).
		Updates(ctx, updates); err != nil {
		log.Error().Err(err).
			Str("client", client.Id).
			Str("application_id", r.ApplicationId).
			Msg("failed to update application after image poll")
	}
	if !r.Success {
		handleFailedImagePull(ctx, &app, r, log)
		return
	}
	if ctx.Err() != nil {
		return
	}

	// An update under a health gate completes once the gate decided.
	var gate time.Duration
	if r.ImagesUpdated && !rolledBack {
		gate = app.HealthGate()
	}
	requestID := recordImagePullHistory(ctx, r, gate > 0, log)
	if ctx.Err() != nil {
		return
	}
	if r.ImagesUpdated && !rolledBack {
		if _, err := deployments.RecordImageUpdate(ctx, r.ApplicationId, requestID, r.Images, gate); err != nil {
			log.Error().Err(err).Str("application_id", r.ApplicationId).Msg("failed to record image update deployment")
			forgetCurrentDeployment(ctx, r.ApplicationId, log)
		}
		sendRetentionSettings(ctx, &app, log)
	}

	sse.PublishUpdate(sse.TopicApplications.For(r.ApplicationId))
	heldBack := !r.ImagesUpdated && len(r.HeldBackImages) > 0
	if gate == 0 && !heldBack {
		go notifications.SendForApplication(r.ApplicationId, models.NotificationEventImageUpdateSucceeded, applicationMessage(&app, "Success: image update succeeded for "+app.Name.String(), ""), log)
	}
}

func handleFailedImagePull(ctx context.Context, app *models.Application, r *messages.PullImagesResult, log *zerolog.Logger) {
	// Only a failed redeploy changed the application. A failed check or pull
	// left the containers as they were.
	var target *models.ApplicationDeployment
	var event *models.ApplicationEvent
	if r.RedeployFailed && ctx.Err() == nil {
		target = automaticRollbackTarget(ctx, app, nil, log)
		if target != nil {
			var err error
			event, err = applicationevents.ForRequest(ctx, r.RequestId, r.ApplicationId)
			if err != nil {
				log.Error().Err(err).Str("applicationId", r.ApplicationId).Msg("failed to look up image update event for rollback")
			}
		}
	}
	rollbackBeforeCompletion := event != nil && event.TriggerId != nil
	if rollbackBeforeCompletion {
		triggerAutomaticRollback(ctx, app, target, models.ApplicationEventSourceDeploymentFailure, event, log)
	}

	writeCtx, cancelWrite := applicationevents.WriteContext(ctx)
	defer cancelWrite()
	recordImagePullHistory(writeCtx, r, false, log)
	sse.PublishUpdate(sse.TopicApplications.For(r.ApplicationId))
	if ctx.Err() != nil {
		return
	}
	errMsg := r.ErrorMessage
	if errMsg == "" {
		errMsg = "image update failed"
	}
	go notifications.SendForApplication(r.ApplicationId, models.NotificationEventImageUpdateFailed, applicationMessage(app, "Error: image update failed for "+app.Name.String(), errMsg), log)
	if target != nil && !rollbackBeforeCompletion {
		triggerAutomaticRollback(ctx, app, target, models.ApplicationEventSourceDeploymentFailure, event, log)
	}
}

// startGatedImageUpdateEvent keeps the image update event of a result under a
// health gate running, and records a running event for periodic updates.
func startGatedImageUpdateEvent(ctx context.Context, r *messages.PullImagesResult, log *zerolog.Logger) string {
	event, err := applicationevents.ForRequest(ctx, r.RequestId, r.ApplicationId)
	if err != nil {
		log.Error().Err(err).Str("application_id", r.ApplicationId).Msg("failed to look up image update event")
		return ""
	}
	if event != nil {
		return r.RequestId
	}
	requestID := r.RequestId
	if requestID == "" {
		requestID = uuid.NewString()
	}
	if _, err := applicationevents.Start(ctx, applicationevents.Params{
		ApplicationID: r.ApplicationId,
		RequestID:     &requestID,
		Type:          models.ApplicationEventImageUpdate,
		Source:        models.ApplicationEventSourceImagePolling,
	}); err != nil {
		log.Error().Err(err).Str("application_id", r.ApplicationId).Msg("failed to record periodic image update event")
		return ""
	}
	return requestID
}

// Prevent reporting a lot of failures for periodic image polling with same error message
func isRepeatedPeriodicFailure(ctx context.Context, r *messages.PullImagesResult, syncStatus models.SyncStatus) bool {
	if r.Success || r.RequestId != "" || r.ImagesUpdated || syncStatus != models.OutOfSync {
		return false
	}
	last, err := gorm.G[models.ApplicationEvent](db.DB).
		Where("application_id = ? AND type = ?", r.ApplicationId, models.ApplicationEventImageUpdate).
		Order("created_at DESC, id DESC").
		First(ctx)
	if err != nil {
		return false
	}
	return last.Status == models.ApplicationEventFailed &&
		last.ErrorMessage != nil && *last.ErrorMessage == r.ErrorMessage
}

// recordImagePullHistory completes the explicit image_update event matching this
// result, or records a completed image_polling event for unsolicited periodic
// results that changed images or failed. Successful no-op polls leave no history.
// An update under a health gate stays running instead. It returns the request
// ID of the event, if one was recorded.
func recordImagePullHistory(ctx context.Context, r *messages.PullImagesResult, gated bool, log *zerolog.Logger) string {
	status := models.ApplicationEventFailed
	switch {
	case r.Success && r.ImagesUpdated:
		status = models.ApplicationEventSucceeded
	case r.Success && len(r.HeldBackImages) > 0:
		status = models.ApplicationEventHeldBack
	case r.Success:
		status = models.ApplicationEventNoChange
	}
	var errMsg *string
	if !r.Success && r.ErrorMessage != "" {
		errMsg = &r.ErrorMessage
	}
	if status == models.ApplicationEventHeldBack {
		msg := heldBackMessage(r.HeldBackImages)
		errMsg = &msg
	}
	if gated {
		return startGatedImageUpdateEvent(ctx, r, log)
	}

	matched, err := applicationevents.Complete(ctx, r.RequestId, r.ApplicationId, status, errMsg)
	if err != nil {
		log.Error().Err(err).Str("application_id", r.ApplicationId).Msg("failed to complete image update event")
		return ""
	}
	if matched {
		return r.RequestId
	}
	if status == models.ApplicationEventNoChange {
		return ""
	}

	// Periodic updates carry no request ID. One is generated so the deployment
	// recorded for the update can be linked to the event.
	requestID := r.RequestId
	if requestID == "" && status == models.ApplicationEventSucceeded {
		requestID = uuid.NewString()
	}
	params := applicationevents.Params{
		ApplicationID: r.ApplicationId,
		Type:          models.ApplicationEventImageUpdate,
		Source:        models.ApplicationEventSourceImagePolling,
	}
	if requestID != "" {
		params.RequestID = &requestID
	}
	if _, err := applicationevents.RecordCompleted(ctx, params, status, errMsg); err != nil {
		log.Error().Err(err).Str("application_id", r.ApplicationId).Msg("failed to record periodic image update event")
		return ""
	}
	return requestID
}

// heldBackMessage explains in the history why image updates were held back.
func heldBackMessage(images []*messages.HeldBackImage) string {
	var msg strings.Builder
	msg.WriteString("Held back by the minimum release age:")
	for _, image := range images {
		msg.WriteString("\n" + image.Image + ": " + image.Reason)
	}
	return msg.String()
}

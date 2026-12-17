package websocket

import (
	"context"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

// handleRollbackResult applies the agent's result of a rollback. A rolled back
// application runs the target deployment, which drifts from its commit in Git,
// so it stays out of sync. A failed rollback is not retried.
func handleRollbackResult(ctx context.Context, agentID string, app *models.Application, event *models.ApplicationEvent, result *messages.DeployResult, log *zerolog.Logger) {
	if !result.Success {
		errMsg := result.ErrorMessage
		if errMsg == "" {
			errMsg = "rollback failed"
		}
		completeDeployEvent(ctx, result, models.ApplicationEventFailed, &errMsg, log)
		lastSyncError := "rollback failed: " + errMsg
		// What runs after a failed rollback is unknown.
		if _, err := gorm.G[models.Application](db.DB).
			Where("id = ? AND agent_id = ?", app.Id, agentID).
			Select("SyncStatus", "LastSyncError", "CurrentDeploymentId", "CatchUpPending").
			Updates(ctx, models.Application{SyncStatus: models.OutOfSync, LastSyncError: &lastSyncError, CatchUpPending: false}); err != nil {
			log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to update application after failed rollback")
		}
		sse.PublishUpdate(sse.TopicApplications.For(app.Id))
		if ctx.Err() == nil {
			go notifications.SendForApplication(app.Id, models.NotificationEventRollbackFailed, applicationMessage(app, "Error: rollback failed for "+app.Name.String()+": "+errMsg, errMsg), log)
		}
		return
	}

	completeDeployEvent(ctx, result, models.ApplicationEventSucceeded, nil, log)
	now := time.Now()
	updates := models.Application{
		SyncStatus:          models.OutOfSync,
		CurrentDeploymentId: event.DeploymentId,
		RolledBackAt:        &now,
		RolledBackCommit:    event.CommitHash,
		RolledBackReason:    app.LastSyncError,
		AutoSyncPaused:      app.RollbackPauseAutoSync,
	}
	columns := []any{"CurrentDeploymentId", "RolledBackAt", "RolledBackCommit", "RolledBackReason", "AutoSyncPaused", "CatchUpPending"}
	// A user rolled back on purpose, which auto-sync must not undo. An
	// automatic rollback keeps the error of the failed deployment as its reason.
	if event.Source == models.ApplicationEventSourceManual {
		updates.RolledBackReason = nil
		updates.AutoSyncPaused = true
		columns = append(columns, "LastSyncError")
	}
	if _, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND agent_id = ?", app.Id, agentID).
		Select("SyncStatus", columns...).
		Updates(ctx, updates); err != nil {
		log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to mark application as rolled back")
		return
	}
	sse.PublishUpdate(sse.TopicApplications.For(app.Id))
	SendAgentSettings(ctx, agentID, log)

	data := applicationMessage(app, "Warning: "+app.Name.String()+" was rolled back", "")
	if event.CommitHash != nil && *event.CommitHash != "" {
		data.Commit = utils.ShortCommit(*event.CommitHash)
		data.Message += " to " + data.Commit
	}
	go notifications.SendForApplication(app.Id, models.NotificationEventRollbackSucceeded, data, log)
}

// clearRollbackState ends the rolled back state once the application was
// deployed from Git again.
func clearRollbackState(ctx context.Context, agentID string, app *models.Application, log *zerolog.Logger) {
	if app.RolledBackAt == nil && !app.AutoSyncPaused {
		return
	}
	if _, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND agent_id = ?", app.Id, agentID).
		Select("RolledBackAt", "RolledBackCommit", "RolledBackReason", "AutoSyncPaused").
		Updates(ctx, models.Application{}); err != nil {
		log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to clear rollback state")
		return
	}
	sse.PublishUpdate(sse.TopicApplications.For(app.Id))
	SendAgentSettings(ctx, agentID, log)
}

// SendAgentSettings pushes the settings of the agent's applications again,
// e.g. after a rollback paused image polling or x-orcacd changed them.
func SendAgentSettings(ctx context.Context, agentID string, log *zerolog.Logger) {
	if DefaultHub != nil {
		DefaultHub.refreshAgentSettings(ctx, agentID, log)
	}
}

func (h *Hub) refreshAgentSettings(ctx context.Context, agentID string, log *zerolog.Logger) {
	if _, connected := h.GetClient(agentID); !connected {
		return
	}
	apps, err := gorm.G[models.Application](db.DB).
		Select("id", "name", "image_poll_enabled", "image_poll_interval_seconds", "rolled_back_at",
			"delete_old_images", "rollback_enabled", "current_deployment_id", "minimum_release_age_seconds",
			"release_age_allowed_registries", "release_age_service_overrides", "release_age_exempt_services").
		Where("agent_id = ?", agentID).Find(ctx)
	if err != nil {
		log.Error().Err(err).Str("agent_id", agentID).Msg("failed to load applications for agent settings")
		return
	}
	h.SendAgentSettings(ctx, agentID, apps)
}

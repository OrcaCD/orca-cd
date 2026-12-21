package websocket

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/rs/zerolog"
	"gorm.io/gorm"
)

const CapabilitySelfUpdate = "self-update"

const (
	agentUpdateTimeout            = 15 * time.Minute
	agentUpdateReplacingTimeout   = 5 * time.Minute
	agentUpdateOfflineGracePeriod = 5 * time.Minute
	maxReportedImageRefLength     = 512
	maxAgentUpdateErrorLength     = 4 << 10
	maxAgentUpdateLogLength       = 64 << 10
)

const agentUpdateExpiredError = "The agent did not report the update in time. Check it on its host with `docker ps` and `docker logs`, and start it again with `docker compose up -d` if it is gone."

var (
	ErrAgentUpdateUnsupported = errors.New("agent cannot update itself")
	ErrAgentUpdateRunning     = errors.New("an update of the agent is already running")
)

var runningAgentUpdateStates = []models.AgentUpdateState{
	models.AgentUpdateStatePending,
	models.AgentUpdateStatePulling,
	models.AgentUpdateStateReplacing,
}

func (h *Hub) StartAgentUpdate(ctx context.Context, agentID, fromVersion, targetVersion string) (*models.AgentUpdate, error) {
	client, ok := h.GetClient(agentID)
	if !ok {
		return nil, ErrAgentOffline
	}
	if !client.hasCapability(CapabilitySelfUpdate) {
		return nil, ErrAgentUpdateUnsupported
	}

	update := models.AgentUpdate{
		AgentId:       agentID,
		State:         models.AgentUpdateStatePending,
		FromVersion:   fromVersion,
		TargetVersion: targetVersion,
	}
	if err := gorm.G[models.AgentUpdate](db.DB).Create(ctx, &update); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "unique constraint") {
			return nil, ErrAgentUpdateRunning
		}
		return nil, err
	}

	sent, offline, unsupported := h.SendStatus(agentID, &messages.ServerMessage{
		Payload: &messages.ServerMessage_AgentUpdateRequest{
			AgentUpdateRequest: &messages.AgentUpdateRequest{RequestId: update.Id, TargetVersion: targetVersion},
		},
	}, CapabilitySelfUpdate)
	if !sent {
		_, _ = gorm.G[models.AgentUpdate](db.DB).Where("id = ?", update.Id).Delete(context.WithoutCancel(ctx))
		switch {
		case offline:
			return nil, ErrAgentOffline
		case unsupported:
			return nil, ErrAgentUpdateUnsupported
		}
		return nil, errors.New("could not queue the update request")
	}
	return &update, nil
}

func handleAgentUpdateStatus(parent context.Context, client *Client, status *messages.AgentUpdateStatus, log *zerolog.Logger) {
	if status == nil {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	attempt := gorm.G[models.AgentUpdate](db.DB).Where("id = ? AND agent_id = ?", status.RequestId, client.Id)
	now := time.Now()
	var (
		rows int
		err  error
	)
	switch status.Phase {
	case messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_PULLING:
		rows, err = attempt.Where("state = ?", models.AgentUpdateStatePending).
			Update(ctx, "state", models.AgentUpdateStatePulling)
	case messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_REPLACING:
		rows, err = attempt.Where("state IN ?", []models.AgentUpdateState{models.AgentUpdateStatePending, models.AgentUpdateStatePulling}).
			Updates(ctx, models.AgentUpdate{State: models.AgentUpdateStateReplacing, ReplacingAt: &now})
	case messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_FAILED, messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_ROLLED_BACK:
		rows, err = attempt.Where("state IN ?", runningAgentUpdateStates).
			Updates(ctx, models.AgentUpdate{
				State:      models.AgentUpdateStateFailed,
				Error:      reportedText(status.ErrorMessage, maxAgentUpdateErrorLength),
				Log:        reportedText(status.LogTail, maxAgentUpdateLogLength),
				FinishedAt: &now,
			})
	case messages.AgentUpdatePhase_AGENT_UPDATE_PHASE_COMPLETED:
		if status.LogTail == "" {
			return
		}
		// The new agent may report its version before it sends this.
		states := append([]models.AgentUpdateState{models.AgentUpdateStateSucceeded}, runningAgentUpdateStates...)
		rows, err = attempt.Where("state IN ?", states).
			Update(ctx, "log", reportedText(status.LogTail, maxAgentUpdateLogLength))
	default:
		log.Warn().Str("client", client.Id).Str("phase", status.Phase.String()).Msg("ignoring an update status with an unknown phase")
		return
	}
	if err != nil {
		log.Error().Err(err).Str("agent_id", client.Id).Str("request_id", status.RequestId).Msg("failed to store the agent update status")
		return
	}
	if rows == 0 {
		log.Debug().Str("agent_id", client.Id).Str("request_id", status.RequestId).Msg("ignoring an update status that matches no running update")
		return
	}
	sse.PublishUpdate(sse.TopicAgents.For(client.Id))
}

func completeAgentUpdate(ctx context.Context, agentID, reportedVersion string, log *zerolog.Logger) {
	latest, err := gorm.G[models.AgentUpdate](db.DB).
		Where("agent_id = ?", agentID).
		Order("created_at DESC, id DESC").
		First(ctx)
	if err != nil {
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			log.Error().Err(err).Str("agent_id", agentID).Msg("failed to look up the latest agent update")
		}
		return
	}
	if !version.SameRelease(latest.TargetVersion, reportedVersion) {
		return
	}

	now := time.Now()
	rows, err := gorm.G[models.AgentUpdate](db.DB).
		Where("id = ? AND (state IN ? OR (state = ? AND error = ?))",
			latest.Id, runningAgentUpdateStates, models.AgentUpdateStateFailed, agentUpdateExpiredError).
		Select("State", "Error", "FinishedAt").
		Updates(ctx, models.AgentUpdate{State: models.AgentUpdateStateSucceeded, FinishedAt: &now})
	if err != nil {
		log.Error().Err(err).Str("agent_id", agentID).Msg("failed to complete the agent update")
		return
	}
	if rows > 0 {
		log.Info().Str("agent_id", agentID).Str("version", reportedVersion).Msg("agent update completed")
	}
}

func ExpireAgentUpdates(ctx context.Context, now time.Time) ([]string, error) {
	stale, err := gorm.G[models.AgentUpdate](db.DB).
		Select("id", "agent_id").
		Where("state IN ? AND (created_at < ? OR (state = ? AND replacing_at < ?))",
			runningAgentUpdateStates,
			now.Add(-agentUpdateTimeout),
			models.AgentUpdateStateReplacing, now.Add(-agentUpdateReplacingTimeout)).
		Find(ctx)
	if err != nil {
		return nil, err
	}

	var agentIDs []string
	for i := range stale {
		rows, err := gorm.G[models.AgentUpdate](db.DB).
			Where("id = ? AND state IN ?", stale[i].Id, runningAgentUpdateStates).
			Updates(ctx, models.AgentUpdate{State: models.AgentUpdateStateFailed, Error: agentUpdateExpiredError, FinishedAt: &now})
		if err != nil {
			return agentIDs, err
		}
		if rows > 0 {
			agentIDs = append(agentIDs, stale[i].AgentId)
		}
	}
	return agentIDs, nil
}

func agentOfflineDelay(agentID string) time.Duration {
	if db.DB == nil {
		return agentOfflineGracePeriod
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	replacing, err := gorm.G[models.AgentUpdate](db.DB).
		Where("agent_id = ? AND state = ?", agentID, models.AgentUpdateStateReplacing).
		Count(ctx, "*")
	if err != nil || replacing == 0 {
		return agentOfflineGracePeriod
	}
	return agentUpdateOfflineGracePeriod
}

func reportedText(text string, limit int) string {
	if len(text) > limit {
		text = text[len(text)-limit:]
	}
	return strings.ToValidUTF8(text, "")
}

func reportedInstallation(installation *messages.AgentInstallation) (string, models.AgentUpdateBlocker) {
	if installation == nil {
		return "", models.AgentUpdateBlockerNone
	}
	imageRef := strings.TrimSpace(installation.ImageRef)
	if len(imageRef) > maxReportedImageRefLength {
		imageRef = imageRef[:maxReportedImageRefLength]
	}
	return strings.ToValidUTF8(imageRef, ""), blockerFromProto(installation.Blocker)
}

func blockerFromProto(blocker messages.AgentUpdateBlocker) models.AgentUpdateBlocker {
	switch blocker {
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_IN_CONTAINER:
		return models.AgentUpdateBlockerNotInContainer
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_LOCAL_IMAGE:
		return models.AgentUpdateBlockerLocalImage
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_ORCHESTRATED:
		return models.AgentUpdateBlockerOrchestrated
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_AUTO_REMOVE:
		return models.AgentUpdateBlockerAutoRemove
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_DISABLED:
		return models.AgentUpdateBlockerDisabled
	case messages.AgentUpdateBlocker_AGENT_UPDATE_BLOCKER_NOT_COMPOSE:
		return models.AgentUpdateBlockerNotCompose
	}
	return models.AgentUpdateBlockerNone
}

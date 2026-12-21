package routes

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/restapi"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/OrcaCD/orca-cd/internal/version"
	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

type agentUpdateResponse struct {
	ImageRef         *string                          `json:"imageRef" required:"true" nullable:"true" doc:"The image the agent runs, as reported by the agent"`
	AvailableVersion *string                          `json:"availableVersion" required:"true" nullable:"true" doc:"The hub version, if the agent is older"`
	ManualReason     *version.AgentUpdateManualReason `json:"manualReason" required:"true" nullable:"true" enum:"pinned,tag_not_covered,unsupported,not_compose,disabled,agent_too_old" doc:"Why the agent has to be updated by hand. Empty if the hub can update it."`
	State            *models.AgentUpdateState         `json:"state" required:"true" nullable:"true" enum:"pending,pulling,replacing,succeeded,failed"`
	TargetVersion    *string                          `json:"targetVersion" required:"true" nullable:"true"`
	Error            *string                          `json:"error" required:"true" nullable:"true"`
	Log              *string                          `json:"log" required:"true" nullable:"true" doc:"The end of the log of the new agent, after a rollback"`
	StartedAt        *string                          `json:"startedAt" required:"true" nullable:"true" format:"date-time"`
	FinishedAt       *string                          `json:"finishedAt" required:"true" nullable:"true" format:"date-time"`
}

func toAgentUpdateResponse(agent *models.Agent, latest *models.AgentUpdate) agentUpdateResponse {
	response := agentUpdateResponse{}
	if agent.ImageRef != "" {
		response.ImageRef = &agent.ImageRef
	}

	offer := version.EvaluateAgentUpdate(version.Version, agent.Version, agent.ImageRef, string(agent.UpdateBlocker), selfUpdateCapable(agent.Id))
	if offer.AvailableVersion != "" {
		response.AvailableVersion = &offer.AvailableVersion
	}
	if offer.ManualReason != "" {
		response.ManualReason = &offer.ManualReason
	}

	if latest == nil {
		return response
	}
	response.State = &latest.State
	response.TargetVersion = &latest.TargetVersion
	if latest.Error != "" {
		response.Error = &latest.Error
	}
	if latest.Log != "" {
		response.Log = &latest.Log
	}
	startedAt := latest.CreatedAt.Format(time.RFC3339)
	response.StartedAt = &startedAt
	if latest.FinishedAt != nil {
		finishedAt := latest.FinishedAt.Format(time.RFC3339)
		response.FinishedAt = &finishedAt
	}
	return response
}

func selfUpdateCapable(agentID string) bool {
	if websocket.DefaultHub == nil {
		return true
	}
	client, ok := websocket.DefaultHub.GetClient(agentID)
	return !ok || slices.Contains(client.Capabilities(), websocket.CapabilitySelfUpdate)
}

func latestAgentUpdate(ctx context.Context, agentID string) (*models.AgentUpdate, error) {
	latest, err := latestAgentUpdates(ctx, []string{agentID})
	return latest[agentID], err
}

func latestAgentUpdates(ctx context.Context, agentIDs []string) (map[string]*models.AgentUpdate, error) {
	latest := make(map[string]*models.AgentUpdate, len(agentIDs))
	if len(agentIDs) == 0 {
		return latest, nil
	}

	updates, err := gorm.G[models.AgentUpdate](db.DB).
		Where(`agent_id IN ? AND id = (
			SELECT latest.id FROM agent_updates latest
			WHERE latest.agent_id = agent_updates.agent_id
			ORDER BY latest.created_at DESC, latest.id DESC LIMIT 1)`, agentIDs).
		Find(ctx)
	if err != nil {
		return nil, err
	}
	for i := range updates {
		latest[updates[i].AgentId] = &updates[i]
	}
	return latest, nil
}

var UpgradeAgentHandler = restapi.Handler(huma.Operation{
	OperationID:   "upgrade-agent",
	Method:        http.MethodPost,
	Path:          "/agents/{id}/upgrade",
	DefaultStatus: http.StatusAccepted,
	Summary:       "Update an agent",
	Description: "Asks the agent to update itself to the version of the hub. The update is done once the agent reconnects with that version, " +
		"so poll the agent or follow the live updates. " + requires(models.ResourceAgent, models.ActionUpgrade),
	Tags:     []string{tagAgents},
	Security: restapi.Authenticated,
	Errors:   []int{http.StatusNotFound, http.StatusForbidden, http.StatusConflict},
}, func(ctx context.Context, input *idInput) (*agentOutput, error) {
	agent, err := gorm.G[models.Agent](db.DB).Where("id = ?", input.ID).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, huma.Error404NotFound("agent not found")
		}
		return nil, internalError()
	}

	hub := websocket.DefaultHub
	if _, online := hub.GetClient(agent.Id); !online {
		return nil, huma.Error409Conflict("the agent is offline")
	}
	offer := version.EvaluateAgentUpdate(version.Version, agent.Version, agent.ImageRef, string(agent.UpdateBlocker),
		!hub.LacksCapability(agent.Id, websocket.CapabilitySelfUpdate))
	if offer.AvailableVersion == "" {
		return nil, huma.Error409Conflict("there is no update available for the agent")
	}
	if offer.ManualReason != "" {
		return nil, huma.Error409Conflict("the agent has to be updated manually: " + string(offer.ManualReason))
	}

	syncing, err := gorm.G[models.Application](db.DB).
		Where("agent_id = ? AND sync_status = ?", agent.Id, models.Syncing).
		Count(ctx, "*")
	if err != nil {
		return nil, internalError()
	}
	if syncing > 0 {
		return nil, huma.Error409Conflict("an application of the agent is syncing")
	}

	update, err := hub.StartAgentUpdate(ctx, agent.Id, agent.Version, offer.AvailableVersion)
	switch {
	case errors.Is(err, websocket.ErrAgentOffline):
		return nil, huma.Error409Conflict("the agent is offline")
	case errors.Is(err, websocket.ErrAgentUpdateUnsupported):
		return nil, huma.Error409Conflict("the agent has to be updated manually: " + string(version.AgentUpdateAgentTooOld))
	case errors.Is(err, websocket.ErrAgentUpdateRunning):
		return nil, huma.Error409Conflict("an update of the agent is already running")
	case err != nil:
		return nil, internalError()
	}

	appsCount, err := countApplicationsByAgentID(ctx, agent.Id)
	if err != nil {
		return nil, internalError()
	}

	utils.RecordAuditLog(restapi.GinContext(ctx), "upgrade-requested", "agent", agent.Id, agent.Name.String())
	sse.PublishUpdate(sse.TopicAgents.For(agent.Id))

	return &agentOutput{Body: toAgentResponse(&agent, appsCount, update)}, nil
})

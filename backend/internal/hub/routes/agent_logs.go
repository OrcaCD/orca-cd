package routes

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const agentLogsOfflineMessage = "The agent is offline. Check the container logs directly on the Docker host."

func AgentLogsStreamHandler(c *gin.Context) {
	opts, ok := parseLogsQuery(c, true)
	if !ok {
		return
	}

	claims, ok := auth.GetClaims(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing authentication"})
		return
	}
	user, ok := auth.GetUser(c)
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing authentication"})
		return
	}
	perms, ok := currentPermissions(c)
	if !ok {
		return
	}

	agentID := c.Param("id")
	if !perms.Can(models.ResourceAgent, models.ActionInspect, agentID) {
		c.JSON(http.StatusForbidden, gin.H{"error": "insufficient permissions"})
		return
	}

	if !containerStreamSlots.acquire(user.Id) {
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many open container streams"})
		return
	}
	releaseUser := func() { containerStreamSlots.release(user.Id) }

	agent, err := loadAgentLogTarget(c.Request.Context(), agentID)
	if err != nil {
		releaseUser()
		respondContainerError(c, err)
		return
	}

	release := releaseUser
	if !opts.Follow {
		if !logDownloadSlots.acquire(agent.Id) {
			releaseUser()
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many log downloads are running on this agent, please try again later"})
			return
		}
		release = func() {
			logDownloadSlots.release(agent.Id)
			releaseUser()
		}
	}

	stream, err := websocket.DefaultHub.OpenAgentLogs(c.Request.Context(), agent.Id, opts)
	if err != nil {
		release()
		respondAgentLogOpenError(c, agent.Id, err)
		return
	}
	defer stream.Close()
	defer release()

	streamSSEEvents(c, claims, perms, stream, models.ResourceAgent, models.ActionInspect, agent.Id)
}

func loadAgentLogTarget(ctx context.Context, id string) (models.Agent, error) {
	var agent models.Agent

	if websocket.DefaultHub == nil {
		return agent, huma.Error500InternalServerError("hub not initialized")
	}

	agent, err := gorm.G[models.Agent](db.DB).Where("id = ?", id).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return agent, huma.Error404NotFound("agent not found")
		}
		return agent, internalError()
	}

	if _, online := websocket.DefaultHub.GetClient(agent.Id); !online {
		return agent, huma.Error503ServiceUnavailable(agentLogsOfflineMessage)
	}

	if !websocket.DefaultHub.HasCapability(agent.Id, websocket.CapabilityAgentLogs) {
		return agent, huma.Error422UnprocessableEntity("This agent does not support viewing agent logs. Please update it.")
	}

	return agent, nil
}

func respondAgentLogOpenError(c *gin.Context, agentID string, err error) {
	switch {
	case errors.Is(err, websocket.ErrStreamLimit):
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many open streams on this agent, please try again later"})
	case errors.Is(err, websocket.ErrLogsUnavailable):
		writeAgentLogEndEvent(c, "unavailable", agentLogsUnavailableMessage(err))
	case errors.Is(err, websocket.ErrStreamFailed):
		applicationContainersLog.Warn().Err(err).Str("agent_id", agentID).Msg("agent rejected agent log stream")
		writeAgentLogEndEvent(c, "unavailable", "The agent could not read its own logs.")
	case errors.Is(err, websocket.ErrAgentOffline):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": agentLogsOfflineMessage})
	case errors.Is(err, context.DeadlineExceeded):
		c.JSON(http.StatusGatewayTimeout, gin.H{"error": "The agent did not respond in time. Please try again."})
	case errors.Is(err, context.Canceled):
		c.JSON(499, gin.H{"error": "request canceled"})
	default:
		applicationContainersLog.Error().Err(err).Str("agent_id", agentID).Msg("agent log stream request failed")
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	}
}

func writeAgentLogEndEvent(c *gin.Context, reason, message string) {
	if !startEventStream(c) {
		return
	}
	sseStream{c}.event("end", streamEndEvent{Reason: reason, Error: message})
}

func agentLogsUnavailableMessage(err error) string {
	detail := strings.TrimSpace(strings.TrimPrefix(err.Error(), websocket.ErrLogsUnavailable.Error()+": "))
	if detail == "" || detail == websocket.ErrLogsUnavailable.Error() {
		return "The agent cannot read its own logs."
	}
	return utils.CapitalizeFirst(detail)
}

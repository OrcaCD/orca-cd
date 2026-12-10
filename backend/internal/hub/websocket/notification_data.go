package websocket

import (
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
)

func applicationMessage(app *models.Application, message, errMsg string) notifications.MessageData {
	return notifications.MessageData{
		Message:     message,
		Application: app.Name.String(),
		Commit:      utils.ShortCommit(app.Commit),
		Error:       errMsg,
	}
}

func agentPresenceMessage(agentName string, event models.NotificationEvent) notifications.MessageData {
	if event == models.NotificationEventAgentOffline {
		return notifications.MessageData{
			Message: "Agent " + agentName + " is offline",
			Agent:   agentName,
			Error:   "offline",
		}
	}
	return notifications.MessageData{
		Message: "Agent " + agentName + " is back online",
		Agent:   agentName,
	}
}

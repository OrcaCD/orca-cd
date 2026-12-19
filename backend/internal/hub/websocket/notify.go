package websocket

import (
	"sync"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
	"github.com/rs/zerolog"
)

// pendingNotifications lets tests wait for the notifications still being sent
// before they close the database those read.
var pendingNotifications sync.WaitGroup

// notifyApplication sends a notification in the background, so a slow target
// doesn't hold up the agent message that caused it.
func notifyApplication(applicationID string, event models.NotificationEvent, data notifications.MessageData, log *zerolog.Logger) {
	pendingNotifications.Go(func() {
		notifications.SendForApplication(applicationID, event, data, log)
	})
}

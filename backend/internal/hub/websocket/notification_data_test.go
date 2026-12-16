package websocket

import (
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/notifications"
)

func TestApplicationMessage(t *testing.T) {
	app := &models.Application{Name: crypto.EncryptedString("shop"), Commit: "0123456789abcdef"}

	got := applicationMessage(app, "Error: deployment failed for shop", "exit 1")
	want := notifications.MessageData{
		Message:     "Error: deployment failed for shop",
		Application: "shop",
		Commit:      "0123456",
		Error:       "exit 1",
	}
	if got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}
}

func TestAgentPresenceMessage(t *testing.T) {
	tests := []struct {
		event models.NotificationEvent
		want  notifications.MessageData
	}{
		{
			event: models.NotificationEventAgentOffline,
			want:  notifications.MessageData{Message: "Agent edge is offline", Agent: "edge", Error: "offline"},
		},
		{
			event: models.NotificationEventAgentOnline,
			want:  notifications.MessageData{Message: "Agent edge is back online", Agent: "edge"},
		},
	}

	for _, tt := range tests {
		t.Run(string(tt.event), func(t *testing.T) {
			if got := agentPresenceMessage("edge", tt.event); got != tt.want {
				t.Fatalf("expected %+v, got %+v", tt.want, got)
			}
		})
	}
}

package websocket

import (
	"testing"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"gorm.io/gorm"
)

// A presence notification counts as pending until it was sent, so the test
// cleanup can't close the database it still reads.
func TestNotifyAgentPresence_PendingUntilSent(t *testing.T) {
	setupHandlerTestEnv(t)
	if err := db.DB.AutoMigrate(&models.Notification{}); err != nil {
		t.Fatalf("migrate notifications: %v", err)
	}
	agent := createTestAgent(t, "key-presence-notify")
	// The invalid type fails without a network call and records the error.
	notification := models.Notification{
		Name:      crypto.EncryptedString("presence"),
		Enabled:   true,
		AllAgents: true,
		Events:    models.NotificationEvents,
		Status:    models.NotificationStatusUnknown,
		Type:      models.NotificationType("test-invalid"),
		Config:    crypto.EncryptedString("{}"),
	}
	if err := db.DB.Select("*").Create(&notification).Error; err != nil {
		t.Fatalf("create notification: %v", err)
	}

	log := testLogger()
	notifyAgentPresence(agent.Id, models.NotificationEventAgentOnline, &log)
	notifyAgentPresence("missing-agent", models.NotificationEventAgentOnline, &log)
	pendingNotifications.Wait()

	got, err := gorm.G[models.Notification](db.DB).Where("id = ?", notification.Id).First(t.Context())
	if err != nil {
		t.Fatalf("load notification: %v", err)
	}
	if got.Status != models.NotificationStatusError {
		t.Errorf("status = %q, want the error of the sent notification", got.Status)
	}
}

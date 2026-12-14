package utils

import (
	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/shared/logger"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

var Log = logger.New("audit-log", false)

func RecordAuditLog(c *gin.Context, eventType string, targetType string, targetId string, targetName ...string) {
	var userIdPtr *string

	if user, ok := auth.GetUser(c); ok {
		userIdPtr = &user.Id
	}

	var apiTokenIdPtr *string
	if token, ok := auth.GetAPIToken(c); ok {
		apiTokenIdPtr = &token.Id
	}

	userIdDisplay := "system"
	if userIdPtr != nil {
		userIdDisplay = *userIdPtr
	}

	Log.Debug().
		Str("user", userIdDisplay).
		Str("event", eventType).
		Str("target", targetType).
		Str("targetId", targetId).
		Msg("Recording audit log")

	var targetIdPtr *string
	if targetId != "" {
		targetIdPtr = &targetId
	}

	var targetNamePtr *crypto.EncryptedString
	if len(targetName) > 0 && targetName[0] != "" {
		enc := crypto.EncryptedString(targetName[0])
		targetNamePtr = &enc
	}

	audit := models.AuditLog{
		EventType:  eventType,
		UserId:     userIdPtr,
		TargetType: targetType,
		TargetId:   targetIdPtr,
		TargetName: targetNamePtr,
		APITokenId: apiTokenIdPtr,
	}

	if err := gorm.G[models.AuditLog](db.DB).Create(c.Request.Context(), &audit); err != nil {
		Log.Error().Err(err).Msg("Failed to write audit log to database")
	}
}

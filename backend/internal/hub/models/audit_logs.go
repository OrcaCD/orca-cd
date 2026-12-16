package models

import "github.com/OrcaCD/orca-cd/internal/hub/crypto"

type AuditLog struct {
	Base
	UserId     *string `gorm:"type:text"`
	User       *User   `gorm:"foreignKey:UserId"`
	EventType  string  `gorm:"type:text;not null"`
	TargetType string  `gorm:"type:text;not null"`
	TargetId   *string `gorm:"type:text"`
	// TargetName is the encrypted snapshot of the target's name when the event
	// was recorded, kept as a fallback after the target is deleted.
	TargetName *crypto.EncryptedString `gorm:"type:text"`
	// APITokenId is set when the action was made with an API token. It has no
	// foreign key, so it is kept after the token is revoked.
	APITokenId *string `gorm:"type:text"`
}

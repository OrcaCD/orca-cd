package models

import (
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/crypto"
)

type AgentStatus int

const (
	AgentStatusOffline AgentStatus = 0
	AgentStatusOnline  AgentStatus = 1
	AgentStatusError   AgentStatus = 2
)

type AgentUpdateBlocker string

const (
	AgentUpdateBlockerNone           AgentUpdateBlocker = ""
	AgentUpdateBlockerNotInContainer AgentUpdateBlocker = "not_in_container"
	AgentUpdateBlockerLocalImage     AgentUpdateBlocker = "local_image"
	AgentUpdateBlockerOrchestrated   AgentUpdateBlocker = "orchestrated"
	AgentUpdateBlockerAutoRemove     AgentUpdateBlocker = "auto_remove"
	AgentUpdateBlockerDisabled       AgentUpdateBlocker = "disabled"
	AgentUpdateBlockerNotCompose     AgentUpdateBlocker = "not_compose"
)

type Agent struct {
	Base
	Name                  crypto.EncryptedString `gorm:"type:text;not null"`
	Icon                  string                 `gorm:"type:text;not null;default:server"`
	KeyId                 crypto.EncryptedString `gorm:"type:text;not null;"`
	SigningPublicKey      string                 `gorm:"type:text;not null;default:''"`
	SigningMLDSAPublicKey string                 `gorm:"column:signing_mldsa_public_key;type:text;not null;default:''"`
	Status                AgentStatus            `gorm:"type:integer;default:0"`
	LastSeen              *time.Time
	Version               string             `gorm:"type:text;not null;default:''"`
	DockerVersion         string             `gorm:"type:text;not null;default:''"`
	AllowedIPs            []string           `gorm:"column:allowed_ips;type:text;not null;default:'[]';serializer:json"`
	LastIP                string             `gorm:"column:last_ip;type:text;not null;default:''"`
	Applications          []Application      `gorm:"foreignKey:AgentId;"`
	ImageRef              string             `gorm:"type:text;not null;default:''"`
	UpdateBlocker         AgentUpdateBlocker `gorm:"type:text;not null;default:''"`
}

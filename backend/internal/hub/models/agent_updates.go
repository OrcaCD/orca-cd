package models

import "time"

type AgentUpdateState string

const (
	AgentUpdateStatePending   AgentUpdateState = "pending"
	AgentUpdateStatePulling   AgentUpdateState = "pulling"
	AgentUpdateStateReplacing AgentUpdateState = "replacing"
	AgentUpdateStateSucceeded AgentUpdateState = "succeeded"
	AgentUpdateStateFailed    AgentUpdateState = "failed"
)

// AgentUpdate is one self-update attempt of an agent. Its ID is the request ID
// sent to the agent.
type AgentUpdate struct {
	Base
	AgentId       string           `gorm:"type:text;not null"`
	State         AgentUpdateState `gorm:"type:text;not null"`
	FromVersion   string           `gorm:"type:text;not null"`
	TargetVersion string           `gorm:"type:text;not null"`
	Error         string           `gorm:"type:text;not null;default:''"`
	Log           string           `gorm:"type:text;not null;default:''"`
	ReplacingAt   *time.Time
	FinishedAt    *time.Time
}

func (AgentUpdate) TableName() string {
	return "agent_updates"
}

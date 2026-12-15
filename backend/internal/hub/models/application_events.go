package models

import "time"

type ApplicationEventType string

const (
	ApplicationEventDeployment  ApplicationEventType = "deployment"
	ApplicationEventCommitSync  ApplicationEventType = "commit_sync"
	ApplicationEventImageUpdate ApplicationEventType = "image_update"
	ApplicationEventRollback    ApplicationEventType = "rollback"
)

type ApplicationEventSource string

const (
	ApplicationEventSourceManual             ApplicationEventSource = "manual"
	ApplicationEventSourceApplicationCreated ApplicationEventSource = "application_created"
	ApplicationEventSourceRepositoryPolling  ApplicationEventSource = "repository_polling"
	ApplicationEventSourceRepositoryWebhook  ApplicationEventSource = "repository_webhook"
	ApplicationEventSourceGitHubActions      ApplicationEventSource = "github_actions"
	ApplicationEventSourceImagePolling       ApplicationEventSource = "image_polling"
	ApplicationEventSourceImageWebhook       ApplicationEventSource = "image_webhook"
	ApplicationEventSourceAgentReconnect     ApplicationEventSource = "agent_reconnect"
	// Automatic rollbacks, by what failed.
	ApplicationEventSourceDeploymentFailure ApplicationEventSource = "deployment_failure"
	ApplicationEventSourceHealthCheck       ApplicationEventSource = "health_check"
)

// IsAutomatic reports whether the source triggers syncs without a user, which
// a rollback pauses.
func (s ApplicationEventSource) IsAutomatic() bool {
	switch s {
	case ApplicationEventSourceRepositoryPolling, ApplicationEventSourceRepositoryWebhook,
		ApplicationEventSourceGitHubActions, ApplicationEventSourceImagePolling,
		ApplicationEventSourceImageWebhook, ApplicationEventSourceAgentReconnect:
		return true
	}
	return false
}

type ApplicationEventStatus string

const (
	ApplicationEventRunning   ApplicationEventStatus = "running"
	ApplicationEventSucceeded ApplicationEventStatus = "succeeded"
	ApplicationEventFailed    ApplicationEventStatus = "failed"
	ApplicationEventNoChange  ApplicationEventStatus = "no_change"
	// ApplicationEventHeldBack is an image update the release age policy held back.
	ApplicationEventHeldBack ApplicationEventStatus = "held_back"
	// ApplicationEventDeferred is a deployment waiting for an offline agent to reconnect.
	ApplicationEventDeferred ApplicationEventStatus = "deferred"
)

type ApplicationEvent struct {
	Base
	ApplicationId string                 `gorm:"type:text;not null;index:idx_application_events_app_created,priority:1"`
	Application   Application            `gorm:"foreignKey:ApplicationId;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;"`
	RequestId     *string                `gorm:"type:text;uniqueIndex"`
	TriggerId     *string                `gorm:"type:text;index"`
	Type          ApplicationEventType   `gorm:"type:text;not null"`
	Source        ApplicationEventSource `gorm:"type:text;not null"`
	Status        ApplicationEventStatus `gorm:"type:text;not null"`
	ActorUserId   *string                `gorm:"type:text;index"`
	Actor         *User                  `gorm:"foreignKey:ActorUserId;constraint:OnUpdate:CASCADE,OnDelete:SET NULL;"`
	ActorName     *string                `gorm:"type:text"`
	CommitHash    *string                `gorm:"type:text"`
	CommitMessage *string                `gorm:"type:text"`
	ErrorMessage  *string                `gorm:"type:text"`
	CompletedAt   *time.Time             `gorm:"type:timestamp"`
	// DeploymentId is the deployment the event deployed, or rolled back to.
	DeploymentId *string `gorm:"type:text;index"`
}

func (ApplicationEvent) TableName() string { return "application_events" }

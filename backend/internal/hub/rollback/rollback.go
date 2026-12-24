package rollback

import (
	"context"
	"errors"
	"fmt"

	"github.com/OrcaCD/orca-cd/internal/hub/applicationevents"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/shared/logger"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var Log = logger.New("rollback")

var (
	ErrDeployerNotInitialized = errors.New("application deployer not initialized")
	ErrDeploying              = errors.New("a deployment is already in progress")
	ErrAlreadyRunning         = errors.New("the application already runs this deployment")
)

// Origin identifies what triggered a rollback.
type Origin struct {
	Source      models.ApplicationEventSource
	ActorUserID *string
	ActorName   *string
	TriggerID   *string
}

// Check reports why a user can't roll app back to target right now.
func Check(app *models.Application, target *models.ApplicationDeployment) error {
	if app.SyncStatus == models.Syncing {
		return ErrDeploying
	}
	if app.CurrentDeploymentId != nil && *app.CurrentDeploymentId == target.Id {
		return ErrAlreadyRunning
	}
	return nil
}

// ResumeAutoSync resumes the automatic syncs a rollback paused. It reports
// false if they weren't paused or the application doesn't exist.
func ResumeAutoSync(ctx context.Context, applicationID string) (bool, error) {
	rowsAffected, err := gorm.G[models.Application](db.DB).
		Where("id = ? AND auto_sync_paused = ?", applicationID, true).
		Update(ctx, "auto_sync_paused", false)
	return rowsAffected > 0, err
}

// Trigger dispatches a rollback of app to target and records it as a rollback
// event. The agent's deploy result completes the event.
func Trigger(ctx context.Context, app *models.Application, target *models.ApplicationDeployment, origin Origin) error {
	deployer := application_deployer.DefaultApplicationDeployer
	if deployer == nil {
		return ErrDeployerNotInitialized
	}

	requestID := uuid.NewString()
	params := applicationevents.Params{
		ApplicationID: app.Id,
		RequestID:     &requestID,
		TriggerID:     origin.TriggerID,
		Type:          models.ApplicationEventRollback,
		Source:        origin.Source,
		ActorUserID:   origin.ActorUserID,
		ActorName:     origin.ActorName,
		DeploymentID:  &target.Id,
	}
	if target.Commit != "" {
		params.CommitHash = &target.Commit
	}
	if target.CommitMessage != "" {
		params.CommitMessage = &target.CommitMessage
	}
	// The agent's result is recognized as a rollback by its event. Without the
	// event it would count as a deployment from Git.
	if _, err := applicationevents.Start(ctx, params); err != nil {
		return fmt.Errorf("record rollback event: %w", err)
	}

	return deployer.TriggerRollback(ctx, app, target, requestID)
}

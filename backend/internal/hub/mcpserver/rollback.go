package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	application_deployer "github.com/OrcaCD/orca-cd/internal/hub/deployer"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rollback"
	"github.com/OrcaCD/orca-cd/internal/hub/sse"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

const maxListedDeployments = 50

var listDeploymentsTool = &mcp.Tool{
	Name:        "list_deployments",
	Description: "Lists the recorded deployments of an application with their commit and images, newest first. rollback_application can deploy the earlier successful ones again.",
	Annotations: &mcp.ToolAnnotations{Title: "List deployments", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var rollbackApplicationTool = &mcp.Tool{
	Name: "rollback_application",
	Description: "Deploys an earlier successful deployment again, with the exact images it ran. Automatic syncs are paused afterwards, so they don't undo it. Data in volumes isn't restored. " +
		"Show the user the commit and the images of the deployment from list_deployments and only call it once they agreed. It runs in the background, check its result with get_application.",
	Annotations: &mcp.ToolAnnotations{Title: "Roll back application", DestructiveHint: new(true), OpenWorldHint: new(false)},
}

var resumeAutoSyncTool = &mcp.Tool{
	Name: "resume_auto_sync",
	Description: "Resumes the automatic syncs paused by a rollback. The application keeps running the deployment it was rolled back to until a new commit is deployed. " +
		"Only call it once the user agreed.",
	Annotations: &mcp.ToolAnnotations{Title: "Resume automatic syncs", DestructiveHint: new(false), IdempotentHint: true, OpenWorldHint: new(false)},
}

type deployedImage struct {
	Service string `json:"service"`
	Image   string `json:"image" jsonschema:"the reference pinned by digest, or the image id if it did not come from a registry"`
}

type deployment struct {
	Id            string          `json:"id"`
	Status        string          `json:"status" jsonschema:"succeeded, or verifying while its health is still checked"`
	Commit        string          `json:"commit"`
	CommitMessage string          `json:"commitMessage"`
	DeployedAt    *time.Time      `json:"deployedAt,omitempty"`
	Current       bool            `json:"current" jsonschema:"whether the agent runs it"`
	CanRollBackTo bool            `json:"canRollBackTo"`
	Images        []deployedImage `json:"images"`
}

type listDeploymentsOutput struct {
	Deployments []deployment `json:"deployments"`
}

type rollbackApplicationInput struct {
	ApplicationId string `json:"applicationId" jsonschema:"the id of the application"`
	DeploymentId  string `json:"deploymentId" jsonschema:"the id of the deployment from list_deployments"`
}

func (c *caller) listDeployments(ctx context.Context, _ *mcp.CallToolRequest, in applicationInput) (*mcp.CallToolResult, listDeploymentsOutput, error) {
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, listDeploymentsOutput{}, err
	}
	rows, err := gorm.G[models.ApplicationDeployment](db.DB).
		Omit("compose_file", "additional_files").
		Where("application_id = ? AND status <> ?", application.Id, models.DeploymentPending).
		Order("deployed_at DESC").
		Limit(maxListedDeployments).
		Find(ctx)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to list deployments")
		return nil, listDeploymentsOutput{}, errInternal
	}

	output := listDeploymentsOutput{Deployments: make([]deployment, 0, len(rows))}
	for i := range rows {
		row := &rows[i]
		current := row.Id == deref(application.CurrentDeploymentId)
		images := make([]deployedImage, 0, len(row.Images))
		for _, image := range row.Images {
			ref := image.PinnedRef
			if ref == "" {
				ref = image.ImageId
			}
			images = append(images, deployedImage{Service: image.Service, Image: ref})
		}
		output.Deployments = append(output.Deployments, deployment{
			Id:            row.Id,
			Status:        string(row.Status),
			Commit:        row.Commit,
			CommitMessage: row.CommitMessage,
			DeployedAt:    row.DeployedAt,
			Current:       current,
			CanRollBackTo: !current && row.Status == models.DeploymentSucceeded,
			Images:        images,
		})
	}
	return nil, output, nil
}

func (c *caller) rollbackApplication(ctx context.Context, _ *mcp.CallToolRequest, in rollbackApplicationInput) (*mcp.CallToolResult, startedOutput, error) {
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRollback)
	if err != nil {
		return nil, startedOutput{}, err
	}
	target, err := gorm.G[models.ApplicationDeployment](db.DB).
		Where("id = ? AND application_id = ? AND status = ?", in.DeploymentId, application.Id, models.DeploymentSucceeded).
		First(ctx)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, startedOutput{}, errors.New("deployment not found, list_deployments returns the ones to roll back to")
	}
	if err != nil {
		Log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to load deployment")
		return nil, startedOutput{}, errInternal
	}
	if err := rollback.Check(application, &target); err != nil {
		return nil, startedOutput{}, err
	}

	err = rollback.Trigger(ctx, application, &target, rollback.Origin{
		Source:      models.ApplicationEventSourceManual,
		ActorUserID: &c.user.Id,
		ActorName:   &c.user.Name,
	})
	switch {
	case errors.Is(err, application_deployer.ErrAgentOffline):
		return nil, startedOutput{}, errAgentOffline
	case errors.Is(err, application_deployer.ErrAgentFileSyncUnsupported):
		return nil, startedOutput{}, err
	case err != nil:
		Log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to trigger rollback")
		return nil, startedOutput{}, errInternal
	}

	utils.RecordAuditLog(c.request, "rolled-back", "application", application.Id, application.Name.String())
	sse.PublishUpdate(sse.TopicApplications.For(application.Id))
	return nil, startedOutput{Message: "rollback started"}, nil
}

func (c *caller) resumeAutoSync(ctx context.Context, _ *mcp.CallToolRequest, in applicationInput) (*mcp.CallToolResult, startedOutput, error) {
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRollback)
	if err != nil {
		return nil, startedOutput{}, err
	}
	resumed, err := rollback.ResumeAutoSync(ctx, application.Id)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to resume auto-sync")
		return nil, startedOutput{}, errInternal
	}
	if !resumed {
		return nil, startedOutput{Message: "auto-sync is not paused"}, nil
	}
	utils.RecordAuditLog(c.request, "resumed-auto-sync", "application", application.Id, application.Name.String())
	sse.PublishUpdate(sse.TopicApplications.For(application.Id))
	return nil, startedOutput{Message: "auto-sync resumed"}, nil
}

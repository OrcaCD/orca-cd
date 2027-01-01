package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

var listImageUpdatesTool = &mcp.Tool{
	Name: "list_image_updates",
	Description: "Lists the images of an application with whether a newer one is available as of the last check, and why an update is held back, for example by the minimum release age. " +
		"Without a check yet, the agent is asked for one: call it again after a moment.",
	Annotations: &mcp.ToolAnnotations{Title: "List image updates", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var pullImagesTool = &mcp.Tool{
	Name: "pull_images",
	Description: "Pulls newer images of an application and recreates the services whose image changed, which interrupts them. " +
		"Services without automatic updates and images that are too new are left as they are. " +
		"Show the user the result of list_image_updates first and only call it once they agreed. It runs in the background, check its result with list_application_events.",
	Annotations: &mcp.ToolAnnotations{Title: "Pull images", DestructiveHint: new(true), OpenWorldHint: new(true)},
}

type imageUpdate struct {
	Service        string     `json:"service"`
	Image          string     `json:"image"`
	Status         string     `json:"status" jsonschema:"up_to_date, available, waiting for the minimum release age, blocked by the configuration, updated, failed or disabled when automatic updates of the service are off"`
	CurrentVersion string     `json:"currentVersion,omitempty"`
	CurrentDigest  string     `json:"currentDigest,omitempty"`
	NewVersion     string     `json:"newVersion,omitempty"`
	NewDigest      string     `json:"newDigest,omitempty"`
	EligibleAt     *time.Time `json:"eligibleAt,omitempty" jsonschema:"when a waiting image is old enough"`
	Reason         string     `json:"reason,omitempty"`
}

type listImageUpdatesOutput struct {
	CheckedAt      *time.Time    `json:"checkedAt,omitempty" jsonschema:"when the images were last checked"`
	CheckError     string        `json:"checkError,omitempty" jsonschema:"why the last check failed"`
	CheckRequested bool          `json:"checkRequested,omitempty" jsonschema:"no check succeeded yet and the agent was asked for one"`
	Images         []imageUpdate `json:"images"`
}

type startedOutput struct {
	Message string `json:"message"`
}

func (c *caller) listImageUpdates(ctx context.Context, _ *mcp.CallToolRequest, in applicationInput) (*mcp.CallToolResult, listImageUpdatesOutput, error) {
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, listImageUpdatesOutput{}, err
	}
	rows, err := gorm.G[models.ApplicationImageUpdate](db.DB).Where("application_id = ?", application.Id).Order("service").Find(ctx)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to list image updates")
		return nil, listImageUpdatesOutput{}, errInternal
	}
	checks, err := gorm.G[models.ApplicationImageCheck](db.DB).Where("application_id = ?", application.Id).Find(ctx)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to load image check")
		return nil, listImageUpdatesOutput{}, errInternal
	}

	output := listImageUpdatesOutput{Images: make([]imageUpdate, 0, len(rows))}
	for i := range rows {
		row := &rows[i]
		output.Images = append(output.Images, imageUpdate{
			Service:        row.Service,
			Image:          row.Image,
			Status:         string(row.DisplayedStatus(application)),
			CurrentVersion: row.CurrentVersion,
			CurrentDigest:  row.CurrentDigest,
			NewVersion:     row.NewVersion,
			NewDigest:      row.NewDigest,
			EligibleAt:     row.EligibleAt,
			Reason:         row.Reason,
		})
	}
	if len(checks) > 0 {
		output.CheckedAt, output.CheckError = checks[0].CheckedAt, checks[0].Error
	}
	if output.CheckedAt == nil {
		output.CheckRequested = applications.RequestImageCheck(ctx, application)
	}
	return nil, output, nil
}

func (c *caller) pullImages(ctx context.Context, _ *mcp.CallToolRequest, in applicationInput) (*mcp.CallToolResult, startedOutput, error) {
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionPullImages)
	if err != nil {
		return nil, startedOutput{}, err
	}
	if application.RolledBackAt != nil {
		return nil, startedOutput{}, errors.New("the application is rolled back, deploy it again before pulling images")
	}
	if err := applications.CheckImagePull(application, nil); err != nil {
		return nil, startedOutput{}, err
	}
	if !applications.TriggerImagePull(application, c.origin()) {
		return nil, startedOutput{}, errAgentOffline
	}
	return nil, startedOutput{Message: "image pull started"}, nil
}

// origin records the user as who triggered a change.
func (c *caller) origin() applications.SyncOrigin {
	return applications.SyncOrigin{
		Source:      models.ApplicationEventSourceManual,
		ActorUserID: &c.user.Id,
		ActorName:   &c.user.Name,
	}
}

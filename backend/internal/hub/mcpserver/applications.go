package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/applications"
	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/OrcaCD/orca-cd/internal/shared/composewarnings"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"gorm.io/gorm"
)

// recentEventLimit is how many events get_application returns, enough to see
// why the last deploys failed.
const recentEventLimit = 10

var errApplicationNotFound = errors.New("application not found")

var listApplicationsTool = &mcp.Tool{
	Name:        "list_applications",
	Description: "Lists the applications the token can read, with their sync and health status, the agent that runs them and the last sync error.",
	Annotations: &mcp.ToolAnnotations{Title: "List applications", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

var getApplicationTool = &mcp.Tool{
	Name:        "get_application",
	Description: "Returns an application with its compose file, the warnings found in it, the last sync error and its recent events, which include the errors of failed deploys. list_application_events returns older events.",
	Annotations: &mcp.ToolAnnotations{Title: "Get application", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

const (
	defaultEventLimit = 20
	maxEventLimit     = 100
)

var listApplicationEventsTool = &mcp.Tool{
	Name:        "list_application_events",
	Description: "Lists the deployments, syncs, image updates and rollbacks of an application with who or what triggered them and their errors, newest first.",
	Annotations: &mcp.ToolAnnotations{Title: "List application events", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

type applicationSummary struct {
	Id             string     `json:"id"`
	Name           string     `json:"name"`
	SyncStatus     string     `json:"syncStatus"`
	HealthStatus   string     `json:"healthStatus"`
	RepositoryId   string     `json:"repositoryId"`
	RepositoryName string     `json:"repositoryName"`
	Branch         string     `json:"branch"`
	Path           string     `json:"path" jsonschema:"path of the compose file in the repository"`
	Commit         string     `json:"commit"`
	AgentId        string     `json:"agentId"`
	AgentName      string     `json:"agentName"`
	LastSyncedAt   *time.Time `json:"lastSyncedAt,omitempty"`
	LastSyncError  string     `json:"lastSyncError,omitempty"`
	// RolledBackCommit is set while the application runs an earlier deployment.
	RolledBackCommit string `json:"rolledBackCommit,omitempty" jsonschema:"set while the application was rolled back to the deployment of this commit"`
	AutoSyncPaused   bool   `json:"autoSyncPaused,omitempty" jsonschema:"automatic syncs are paused after a rollback until the application is deployed again"`
	// CatchUpPending is set while a deployment waits for an offline agent.
	CatchUpPending bool `json:"catchUpPending,omitempty" jsonschema:"the latest commit is deployed as soon as the offline agent reconnects"`
}

type listApplicationsOutput struct {
	Applications []applicationSummary `json:"applications"`
}

type applicationInput struct {
	ApplicationId string `json:"applicationId" jsonschema:"the id of the application"`
}

type applicationEvent struct {
	Type          string     `json:"type"`
	Source        string     `json:"source"`
	Status        string     `json:"status"`
	ActorName     string     `json:"actorName,omitempty"`
	Commit        string     `json:"commit,omitempty"`
	CommitMessage string     `json:"commitMessage,omitempty"`
	Error         string     `json:"error,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	CompletedAt   *time.Time `json:"completedAt,omitempty"`
}

type applicationSettings struct {
	AdditionalFilePaths        []string `json:"additionalFilePaths" jsonschema:"repository files deployed next to the compose file"`
	ImagePollEnabled           bool     `json:"imagePollEnabled" jsonschema:"whether the agent looks for newer images on its own"`
	ImagePollIntervalSeconds   int64    `json:"imagePollIntervalSeconds"`
	AutoUpdateDisabledServices []string `json:"autoUpdateDisabledServices" jsonschema:"services whose images are not updated automatically"`
	RollbackEnabled            bool     `json:"rollbackEnabled" jsonschema:"whether a failed deployment is rolled back automatically"`
	RollbackOnDeployFailure    bool     `json:"rollbackOnDeployFailure"`
	RollbackOnUnhealthy        bool     `json:"rollbackOnUnhealthy"`
	RollbackPauseAutoSync      bool     `json:"rollbackPauseAutoSync" jsonschema:"whether a rollback pauses automatic syncs"`
	ManagedSettings            []string `json:"managedSettings" jsonschema:"settings that come from x-orcacd in the compose file and are changed there"`
}

type applicationEventsInput struct {
	ApplicationId string `json:"applicationId" jsonschema:"the id of the application"`
	Limit         int    `json:"limit,omitempty" jsonschema:"how many events to return, 20 by default and at most 100"`
	Offset        int    `json:"offset,omitempty" jsonschema:"how many of the newest events to skip"`
}

type applicationEventsOutput struct {
	Events  []applicationEvent `json:"events"`
	HasMore bool               `json:"hasMore" jsonschema:"whether there are older events"`
}

type applicationDetails struct {
	applicationSummary
	CommitMessage    string                    `json:"commitMessage"`
	ComposeFile      string                    `json:"composeFile"`
	Warnings         []composewarnings.Warning `json:"warnings" jsonschema:"problems found in the compose file"`
	RolledBackReason string                    `json:"rolledBackReason,omitempty"`
	Settings         applicationSettings       `json:"settings"`
	RecentEvents     []applicationEvent        `json:"recentEvents" jsonschema:"the latest events, newest first"`
}

func (c *caller) listApplications(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, listApplicationsOutput, error) {
	apps, err := applications.ListSummaries(ctx, c.perms)
	if err != nil {
		Log.Error().Err(err).Msg("failed to list applications")
		return nil, listApplicationsOutput{}, errInternal
	}

	output := listApplicationsOutput{Applications: make([]applicationSummary, 0, len(apps))}
	for i := range apps {
		output.Applications = append(output.Applications, toApplicationSummary(&apps[i]))
	}
	return nil, output, nil
}

func (c *caller) getApplication(ctx context.Context, _ *mcp.CallToolRequest, in applicationInput) (*mcp.CallToolResult, applicationDetails, error) {
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, applicationDetails{}, err
	}

	events, err := applicationEvents(ctx, application.Id, recentEventLimit, 0)
	if err != nil {
		return nil, applicationDetails{}, err
	}

	details := applicationDetails{
		applicationSummary: toApplicationSummary(application),
		CommitMessage:      application.CommitMessage,
		ComposeFile:        application.ComposeFile.String(),
		Warnings:           composeWarnings(application),
		RecentEvents:       events,
		Settings: applicationSettings{
			AdditionalFilePaths:        nonNil(application.AdditionalFilePaths),
			ImagePollEnabled:           application.ImagePollEnabled,
			ImagePollIntervalSeconds:   application.ImagePollIntervalSeconds,
			AutoUpdateDisabledServices: nonNil(application.AutoUpdateDisabledServices),
			RollbackEnabled:            application.RollbackEnabled,
			RollbackOnDeployFailure:    application.RollbackOnDeployFailure,
			RollbackOnUnhealthy:        application.RollbackOnUnhealthy,
			RollbackPauseAutoSync:      application.RollbackPauseAutoSync,
			ManagedSettings:            nonNil(application.ManagedSettings),
		},
	}
	if application.RolledBackReason != nil {
		details.RolledBackReason = *application.RolledBackReason
	}
	return nil, details, nil
}

func (c *caller) listApplicationEvents(ctx context.Context, _ *mcp.CallToolRequest, in applicationEventsInput) (*mcp.CallToolResult, applicationEventsOutput, error) {
	if in.Limit == 0 {
		in.Limit = defaultEventLimit
	}
	if in.Limit < 1 || in.Limit > maxEventLimit || in.Offset < 0 {
		return nil, applicationEventsOutput{}, errors.New("limit must be between 1 and 100 and offset at least 0")
	}
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, applicationEventsOutput{}, err
	}

	// One more than asked for shows whether there are older ones.
	events, err := applicationEvents(ctx, application.Id, in.Limit+1, in.Offset)
	if err != nil {
		return nil, applicationEventsOutput{}, err
	}
	return nil, applicationEventsOutput{
		Events:  events[:min(len(events), in.Limit)],
		HasMore: len(events) > in.Limit,
	}, nil
}

// applicationEvents returns the events of an application, newest first.
func applicationEvents(ctx context.Context, applicationID string, limit, offset int) ([]applicationEvent, error) {
	rows, err := gorm.G[models.ApplicationEvent](db.DB).
		Where("application_id = ?", applicationID).
		Order("created_at DESC, id DESC").
		Offset(offset).
		Limit(limit).
		Find(ctx)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", applicationID).Msg("failed to list application events")
		return nil, errInternal
	}
	events := make([]applicationEvent, 0, len(rows))
	for i := range rows {
		events = append(events, toApplicationEvent(&rows[i]))
	}
	return events, nil
}

// loadApplication loads an application with its repository and agent. An
// application the caller may not use is reported as not found, like one that
// doesn't exist, so its ID doesn't reveal it.
func (c *caller) loadApplication(ctx context.Context, id string, action models.PermissionAction) (*models.Application, error) {
	// IDs are UUIDs, anything else would only end up in the security log.
	if uuid.Validate(id) != nil {
		return nil, errApplicationNotFound
	}
	if !c.perms.Can(models.ResourceApplication, action, id) {
		seclog.Warn(c.request, seclog.AccessDenied, "reason", "insufficient_permissions",
			"resource", string(models.ResourceApplication), "action", string(action), "resource_id", id)
		return nil, errApplicationNotFound
	}

	query := gorm.G[models.Application](db.DB).
		Preload("Repository", nil).
		Preload("Agent", nil).
		Where("id = ?", id)
	// Only a deploy and a rollback need the files, which are decrypted when they
	// are loaded.
	if action != models.ActionDeploy && action != models.ActionRollback {
		query = query.Omit("additional_files", "previous_compose_file")
	}
	application, err := query.First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errApplicationNotFound
		}
		Log.Error().Err(err).Str("applicationId", id).Msg("failed to load application")
		return nil, errInternal
	}
	return &application, nil
}

func toApplicationSummary(app *models.Application) applicationSummary {
	summary := applicationSummary{
		Id:             app.Id,
		Name:           app.Name.String(),
		SyncStatus:     string(app.SyncStatus),
		HealthStatus:   string(app.HealthStatus),
		RepositoryId:   app.RepositoryId,
		RepositoryName: app.Repository.Name,
		Branch:         app.Branch,
		Path:           app.Path,
		Commit:         app.Commit,
		AgentId:        app.AgentId,
		AgentName:      app.Agent.Name.String(),
		LastSyncedAt:   app.LastSyncedAt,
		AutoSyncPaused: app.AutoSyncPaused,
		CatchUpPending: app.CatchUpPending,
	}
	if app.LastSyncError != nil {
		summary.LastSyncError = *app.LastSyncError
	}
	if app.RolledBackAt != nil && app.RolledBackCommit != nil {
		summary.RolledBackCommit = *app.RolledBackCommit
	}
	return summary
}

func composeWarnings(app *models.Application) []composewarnings.Warning {
	warnings, err := composewarnings.Decode(app.Warnings)
	if err != nil {
		Log.Error().Err(err).Str("applicationId", app.Id).Msg("failed to decode application warnings")
	}
	return warnings
}

func toApplicationEvent(event *models.ApplicationEvent) applicationEvent {
	return applicationEvent{
		Type:          string(event.Type),
		Source:        string(event.Source),
		Status:        string(event.Status),
		ActorName:     deref(event.ActorName),
		Commit:        deref(event.CommitHash),
		CommitMessage: deref(event.CommitMessage),
		Error:         deref(event.ErrorMessage),
		CreatedAt:     event.CreatedAt,
		CompletedAt:   event.CompletedAt,
	}
}

// nonNil keeps a missing list from becoming null in the output.
func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

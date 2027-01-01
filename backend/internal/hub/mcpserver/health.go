package mcpserver

import (
	"context"
	"errors"

	"github.com/OrcaCD/orca-cd/internal/hub/healthhistory"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxHealthIncidents keeps the answer short, incidentCount still counts all.
const maxHealthIncidents = 20

var getApplicationHealthTool = &mcp.Tool{
	Name: "get_application_health",
	Description: "Returns how available an application was in the last 24 hours, 7 days or 30 days, with its latest incidents, the services that failed and the deployment that likely caused them. " +
		"It is based on the recorded health, so it also works while the agent is offline.",
	Annotations: &mcp.ToolAnnotations{Title: "Get application health", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

type applicationHealthInput struct {
	ApplicationId string `json:"applicationId" jsonschema:"the id of the application"`
	Range         string `json:"range,omitempty" jsonschema:"24h, 7d or 30d, 24h by default"`
}

type applicationHealthOutput struct {
	Range                  string                      `json:"range"`
	Current                *healthhistory.CurrentState `json:"current" jsonschema:"null when no health was recorded yet"`
	Availability           *float64                    `json:"availability" jsonschema:"the healthy share of the observed time in percent, null when nothing was observed"`
	HealthySeconds         int64                       `json:"healthySeconds"`
	DowntimeSeconds        int64                       `json:"downtimeSeconds"`
	NoDataSeconds          int64                       `json:"noDataSeconds" jsonschema:"time without data, for example while the agent was offline"`
	IncidentCount          int                         `json:"incidentCount"`
	LongestIncidentSeconds int64                       `json:"longestIncidentSeconds"`
	Incidents              []healthhistory.Incident    `json:"incidents" jsonschema:"the latest incidents and gaps without data, newest first"`
}

func (c *caller) getApplicationHealth(ctx context.Context, _ *mcp.CallToolRequest, in applicationHealthInput) (*mcp.CallToolResult, applicationHealthOutput, error) {
	if in.Range == "" {
		in.Range = string(healthhistory.Range24h)
	}
	healthRange, ok := healthhistory.ParseRange(in.Range)
	if !ok {
		return nil, applicationHealthOutput{}, errors.New("invalid range: must be one of 24h, 7d, 30d")
	}
	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionRead)
	if err != nil {
		return nil, applicationHealthOutput{}, err
	}

	stats, err := healthhistory.GetStats(ctx, application.Id, healthRange, now())
	if err != nil {
		Log.Error().Err(err).Str("applicationId", application.Id).Msg("failed to compute health statistics")
		return nil, applicationHealthOutput{}, errInternal
	}
	return nil, applicationHealthOutput{
		Range:                  string(stats.Range),
		Current:                stats.Current,
		Availability:           stats.Availability,
		HealthySeconds:         stats.HealthySeconds,
		DowntimeSeconds:        stats.DowntimeSeconds,
		NoDataSeconds:          stats.NoDataSeconds,
		IncidentCount:          stats.IncidentCount,
		LongestIncidentSeconds: stats.LongestIncidentSeconds,
		Incidents:              stats.Incidents[:min(len(stats.Incidents), maxHealthIncidents)],
	}, nil
}

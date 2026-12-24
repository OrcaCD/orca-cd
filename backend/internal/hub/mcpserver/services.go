package mcpserver

import (
	"context"
	"errors"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/serviceactions"
	"github.com/gin-gonic/gin"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	serviceActionTimeout = serviceactions.LockWaitTimeout + serviceactions.Timeout + 30*time.Second

	maxActionServices    = 100
	maxServiceNameLength = 255
)

var runServiceActionTool = &mcp.Tool{
	Name: "run_service_action",
	Description: "Starts, restarts or stops the existing containers of an application's services, which can interrupt them. " +
		"Nothing is pulled or recreated, and the next deployment starts stopped services again. " +
		"Tell the user which services are affected and only call it once they agreed. list_containers shows the services.",
	Annotations: &mcp.ToolAnnotations{Title: "Start, restart or stop services", DestructiveHint: new(true), OpenWorldHint: new(false)},
}

type runServiceActionInput struct {
	ApplicationId string   `json:"applicationId" jsonschema:"the id of the application"`
	Action        string   `json:"action" jsonschema:"start, restart or stop"`
	Services      []string `json:"services,omitempty" jsonschema:"the compose services to act on, leave it out for every service of the application"`
}

type serviceAction struct {
	action messages.ServiceAction
	done   string
}

var serviceActions = map[string]serviceAction{
	"start":   {messages.ServiceAction_SERVICE_ACTION_START, "started"},
	"restart": {messages.ServiceAction_SERVICE_ACTION_RESTART, "restarted"},
	"stop":    {messages.ServiceAction_SERVICE_ACTION_STOP, "stopped"},
}

func (c *caller) runServiceAction(ctx context.Context, _ *mcp.CallToolRequest, in runServiceActionInput) (*mcp.CallToolResult, operationOutput, error) {
	action, ok := serviceActions[in.Action]
	if !ok {
		return nil, operationOutput{}, errors.New("action must be start, restart or stop")
	}
	// An empty list would act on every service, which the client may not mean.
	if in.Services != nil && len(in.Services) == 0 {
		return nil, operationOutput{}, errors.New("services is empty, leave it out to act on every service")
	}
	if len(in.Services) > maxActionServices {
		return nil, operationOutput{}, errors.New("too many services")
	}
	for _, service := range in.Services {
		if service == "" || len(service) > maxServiceNameLength {
			return nil, operationOutput{}, errors.New("invalid service name")
		}
	}

	application, err := c.loadApplication(ctx, in.ApplicationId, models.ActionDeploy)
	if err != nil {
		return nil, operationOutput{}, err
	}
	if err := requireAgent(application.AgentId, serviceactions.Capability); err != nil {
		return nil, operationOutput{}, err
	}

	output, err := c.runOperation(ctx, application.Id, serviceActionTimeout, func(ctx context.Context, request *gin.Context) (string, error) {
		result, err := websocket.DefaultHub.RunServiceAction(ctx, application.AgentId, application.Id, action.action, in.Services)
		if err != nil || !result.Success {
			// The agent may have changed some of the services already.
			utils.RecordAuditLog(request, "requested-services-"+in.Action, "application", application.Id, application.Name.String())
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return "", errors.New("the agent did not respond in time, some services may have changed: check them with list_containers")
		}
		if err != nil {
			return "", agentCallError(application.AgentId, err)
		}
		if !result.Success {
			return "", agentFailure(result.ErrorMessage, "the agent failed to "+in.Action+" the services")
		}
		utils.RecordAuditLog(request, action.done+"-services", "application", application.Id, application.Name.String())
		return "services " + action.done, nil
	})
	return nil, output, err
}

package routes

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/db"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/restapi"
	"github.com/OrcaCD/orca-cd/internal/hub/utils"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/logger"
	"github.com/OrcaCD/orca-cd/internal/shared/serviceactions"
	"github.com/danielgtaylor/huma/v2"
	"gorm.io/gorm"
)

var applicationServiceActionsLog = logger.New("application-service-actions")

var serviceActionTimeout = serviceactions.LockWaitTimeout + serviceactions.Timeout + 30*time.Second

const serviceActionAgentOfflineMessage = "The agent is offline. Services can only be started, restarted or stopped while it is connected."

type serviceAction struct {
	action messages.ServiceAction
	done   string
}

var serviceActions = map[string]serviceAction{
	"start":   {messages.ServiceAction_SERVICE_ACTION_START, "started"},
	"restart": {messages.ServiceAction_SERVICE_ACTION_RESTART, "restarted"},
	"stop":    {messages.ServiceAction_SERVICE_ACTION_STOP, "stopped"},
}

type serviceActionRequest struct {
	Services []string `json:"services,omitempty" maxItems:"100" doc:"The compose services to act on. Leave out to act on every service of the application."`
}

var RunApplicationServiceActionHandler = restapi.Handler(huma.Operation{
	OperationID: "run-application-service-action",
	Method:      http.MethodPost,
	Path:        "/applications/{id}/services/{action}",
	Summary:     "Start, restart or stop services of an application",
	Description: "Starts, restarts or stops the existing containers of the services on the agent and waits until it is done. " +
		"Nothing is pulled or recreated, and the next deployment starts stopped services again. " +
		"Answers 422 when the agent is too old, 503 while it is offline, 504 when it doesn't respond in time and " +
		"502 when it fails or a service has no container. " +
		requires(models.ResourceApplication, models.ActionDeploy),
	Tags:     []string{tagApplications},
	Security: restapi.Authenticated,
	Errors: []int{http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusForbidden,
		http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout},
}, func(ctx context.Context, input *struct {
	ID     string `path:"id" doc:"The ID of the application"`
	Action string `path:"action" enum:"start,restart,stop" doc:"What to do with the services"`
	Body   *serviceActionRequest
}) (*restapi.MessageOutput, error) {
	c := restapi.GinContext(ctx)
	action := serviceActions[input.Action]
	var services []string
	if input.Body != nil {
		services = input.Body.Services
	}
	for _, service := range services {
		if service == "" || len(service) > maxServiceNameLength {
			return nil, huma.Error400BadRequest("invalid service name")
		}
	}

	application, err := loadServiceActionTarget(ctx, input.ID)
	if err != nil {
		return nil, err
	}

	// The request context carries the global 30s timeout, which is shorter than
	// stopping slow containers. The audit entry is also written after a timeout, so
	// its context has no deadline.
	detachedCtx := context.WithoutCancel(ctx)
	c.Request = c.Request.WithContext(detachedCtx)
	ctx, cancel := context.WithTimeout(detachedCtx, serviceActionTimeout)
	defer cancel()

	// The server's write timeout is shorter than the action, which would drop the response.
	_ = http.NewResponseController(c.Writer).SetWriteDeadline(time.Now().Add(serviceActionTimeout + envWriteGrace))

	result, err := websocket.DefaultHub.RunServiceAction(ctx, application.AgentId, application.Id, action.action, services)
	if err != nil || !result.Success {
		// The agent may have changed some of the services already.
		utils.RecordAuditLog(c, "requested-services-"+input.Action, "application", application.Id, application.Name.String())
	}
	if err != nil {
		return nil, serviceActionTransportError(application, err)
	}
	if !result.Success {
		return nil, huma.Error502BadGateway(containerAgentError(result.ErrorMessage, "The agent failed to "+input.Action+" the services."))
	}

	utils.RecordAuditLog(c, action.done+"-services", "application", application.Id, application.Name.String())
	return restapi.Message("services " + action.done), nil
})

func loadServiceActionTarget(ctx context.Context, id string) (models.Application, error) {
	var application models.Application

	if websocket.DefaultHub == nil {
		return application, huma.Error500InternalServerError("hub not initialized")
	}

	application, err := gorm.G[models.Application](db.DB).Select("id", "agent_id", "name").Where("id = ?", id).First(ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return application, huma.Error404NotFound("application not found")
		}
		return application, internalError()
	}

	if _, online := websocket.DefaultHub.GetClient(application.AgentId); !online {
		return application, huma.Error503ServiceUnavailable(serviceActionAgentOfflineMessage)
	}

	if !websocket.DefaultHub.HasCapability(application.AgentId, serviceactions.Capability) {
		return application, huma.Error422UnprocessableEntity("This agent can't start, restart or stop services. Please update it.")
	}

	return application, nil
}

func serviceActionTransportError(application models.Application, err error) error {
	switch {
	case errors.Is(err, websocket.ErrAgentOffline):
		return huma.Error503ServiceUnavailable(serviceActionAgentOfflineMessage)
	case errors.Is(err, context.DeadlineExceeded):
		return huma.Error504GatewayTimeout("The agent did not respond in time. Please try again.")
	default:
		applicationServiceActionsLog.Error().Err(err).Str("agent_id", application.AgentId).Msg("service action request failed")
		return internalError()
	}
}

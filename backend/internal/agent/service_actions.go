package agent

import (
	"context"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/serviceactions"
	"github.com/OrcaCD/orca-cd/internal/shared/utils"
)

var serviceActionLockWaitTimeout = serviceactions.LockWaitTimeout

const errServiceActionsUnsupported = "starting, restarting and stopping services is not available on this agent"

func executeServiceAction(ctx context.Context, sender outboundSender, deployer deployExecutor, req *messages.ServiceActionRequest) {
	Log.Info().Str("application_id", req.ApplicationId).Str("request_id", req.RequestId).
		Stringer("action", req.Action).Strs("services", req.Services).Msg("running service action")

	result := &messages.ServiceActionResult{
		RequestId:     req.RequestId,
		ApplicationId: req.ApplicationId,
	}

	controller, ok := deployer.(serviceController)
	if !ok {
		result.ErrorMessage = errServiceActionsUnsupported
		sendServiceActionResult(sender, result)
		return
	}

	maintenanceGate.RLock()
	defer maintenanceGate.RUnlock()
	lock := lockForApplication(req.ApplicationId)
	if !utils.LockWithTimeout(ctx, lock, serviceActionLockWaitTimeout) {
		result.ErrorMessage = errEnvBusy
		sendServiceActionResult(sender, result)
		return
	}
	defer lock.Unlock()

	actionCtx, cancel := context.WithTimeout(ctx, serviceactions.Timeout)
	defer cancel()

	if err := controller.RunServiceAction(actionCtx, req.ApplicationId, req.Action, req.Services); err != nil {
		Log.Error().Err(err).Str("application_id", req.ApplicationId).Str("request_id", req.RequestId).Msg("service action failed")
		result.ErrorMessage = err.Error()
		sendServiceActionResult(sender, result)
		return
	}

	result.Success = true
	sendServiceActionResult(sender, result)
}

func sendServiceActionResult(sender outboundSender, result *messages.ServiceActionResult) {
	if err := sender.SendMessage(&messages.ClientMessage{
		Payload: &messages.ClientMessage_ServiceActionResult{
			ServiceActionResult: result,
		},
	}); err != nil {
		Log.Error().
			Err(err).
			Str("application_id", result.ApplicationId).
			Str("request_id", result.RequestId).
			Msg("failed to send service action result")
	}
}

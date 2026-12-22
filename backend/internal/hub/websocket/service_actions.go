package websocket

import (
	"context"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
)

func (h *Hub) RunServiceAction(ctx context.Context, agentID, applicationID string, action messages.ServiceAction, services []string) (*messages.ServiceActionResult, error) {
	return requestPending(ctx, h, h.pendingServiceActions, agentID, applicationID, func(requestID string) *messages.ServerMessage {
		return &messages.ServerMessage{
			Payload: &messages.ServerMessage_ServiceActionRequest{
				ServiceActionRequest: &messages.ServiceActionRequest{
					RequestId:     requestID,
					ApplicationId: applicationID,
					Action:        action,
					Services:      services,
				},
			},
		}
	})
}

func (h *Hub) ResolveServiceActionResult(agentID string, result *messages.ServiceActionResult) bool {
	return resolvePending(h, h.pendingServiceActions, agentID, result.RequestId, result.ApplicationId, result)
}

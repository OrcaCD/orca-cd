package mcpserver

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/middleware"
	"github.com/OrcaCD/orca-cd/internal/hub/websocket"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var (
	errAgentOffline    = errors.New("the agent is offline, this only works while it is connected")
	errAgentTimeout    = errors.New("the agent did not respond in time, try again")
	errTooManyCalls    = errors.New("too many calls at once or in a short time, wait a few seconds and try again")
	errContainerAbsent = errors.New("container not found, list_containers returns the current ones")
)

// maxRemoteCallsPerUser is how many calls of a user may wait for agents or Git
// providers at once, so one user can't take all streams of an agent.
const maxRemoteCallsPerUser = 4

// remoteCalls limits the tools that ask an agent or a Git provider like the
// container routes of the REST API. The endpoint itself has no limit, as most tools only read the
// database.
var remoteCalls = newCallLimiter()

type callLimiter struct {
	rate *middleware.KeyLimiter

	mu      sync.Mutex
	running map[string]int
}

func newCallLimiter() *callLimiter {
	return &callLimiter{rate: middleware.NewKeyLimiter(time.Second, 20), running: map[string]int{}}
}

func (l *callLimiter) acquire(userID string) bool {
	if !l.rate.Allow(userID) {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running[userID] >= maxRemoteCallsPerUser {
		return false
	}
	l.running[userID]++
	return true
}

func (l *callLimiter) release(userID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.running[userID]--; l.running[userID] <= 0 {
		delete(l.running, userID)
	}
}

// remoteTool is guardTool for the tools that ask an agent or a Git provider.
func remoteTool[In, Out any](c *caller, handler mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return guardTool(func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		if !remoteCalls.acquire(c.user.Id) {
			var zero Out
			return nil, zero, errTooManyCalls
		}
		defer remoteCalls.release(c.user.Id)
		return handler(ctx, req, in)
	})
}

// requireAgent checks that the agent is connected and can do what a tool needs.
func requireAgent(agentID, capability string) error {
	if websocket.DefaultHub == nil {
		return errInternal
	}
	if _, online := websocket.DefaultHub.GetClient(agentID); !online {
		return errAgentOffline
	}
	if !websocket.DefaultHub.HasCapability(agentID, capability) {
		return errors.New("the agent is too old for this, it must be updated first")
	}
	return nil
}

// agentCallError turns the error of a request to an agent into one the client
// can act on.
func agentCallError(agentID string, err error) error {
	switch {
	case errors.Is(err, websocket.ErrAgentOffline):
		return errAgentOffline
	case errors.Is(err, context.DeadlineExceeded):
		return errAgentTimeout
	case errors.Is(err, websocket.ErrContainerNotFound):
		return errContainerAbsent
	case errors.Is(err, websocket.ErrStreamLimit):
		return errTooManyCalls
	default:
		Log.Error().Err(err).Str("agentId", agentID).Msg("agent request failed")
		return errInternal
	}
}

// agentFailure is the error an agent answered a request with.
func agentFailure(message, fallback string) error {
	if message == "" {
		message = fallback
	}
	return errors.New(message)
}

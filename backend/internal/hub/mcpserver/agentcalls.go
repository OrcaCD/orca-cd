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
	errTooManyCalls    = errors.New("too many calls that ask an agent, wait a few seconds and try again")
	errContainerAbsent = errors.New("container not found, list_containers returns the current ones")
)

// maxAgentCallsPerUser is how many calls of a user may wait for agents at
// once, so one user can't take all streams of an agent.
const maxAgentCallsPerUser = 4

// agentCalls limits the tools that ask an agent like the container routes of
// the REST API. The endpoint itself has no limit, as most tools only read the
// database.
var agentCalls = newCallLimiter()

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
	if l.running[userID] >= maxAgentCallsPerUser {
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

// agentTool is guardTool for the tools that ask an agent.
func agentTool[In, Out any](c *caller, handler mcp.ToolHandlerFor[In, Out]) mcp.ToolHandlerFor[In, Out] {
	return guardTool(func(ctx context.Context, req *mcp.CallToolRequest, in In) (*mcp.CallToolResult, Out, error) {
		if !agentCalls.acquire(c.user.Id) {
			var zero Out
			return nil, zero, errTooManyCalls
		}
		defer agentCalls.release(c.user.Id)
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

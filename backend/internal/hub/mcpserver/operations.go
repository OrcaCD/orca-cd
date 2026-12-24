package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/seclog"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	operationRunning   = "running"
	operationSucceeded = "succeeded"
	operationFailed    = "failed"

	// operationTTL is how long the result of a finished operation can be read.
	operationTTL = 30 * time.Minute
	// maxRunningOperationsPerUser limits the work that outlives its call, which
	// remoteCalls doesn't count.
	maxRunningOperationsPerUser = 4
)

// operationWait is how long a call waits for an operation, so most of them
// answer with the result. It leaves time to answer before toolTimeout. Tests
// shorten it.
var operationWait = 20 * time.Second

var errOperationNotFound = errors.New("operation not found, results are kept for 30 minutes and lost when OrcaCD restarts")

var getOperationTool = &mcp.Tool{
	Name:        "get_operation",
	Description: "Returns the result of an operation that was still running when its tool answered. Waits up to 20 seconds for it to finish.",
	Annotations: &mcp.ToolAnnotations{Title: "Get operation", ReadOnlyHint: true, OpenWorldHint: new(false)},
}

type operationInput struct {
	OperationId string `json:"operationId" jsonschema:"the operationId another tool returned"`
}

type operationOutput struct {
	OperationId string `json:"operationId"`
	Status      string `json:"status" jsonschema:"running, succeeded or failed. Call get_operation for the result of a running one"`
	Message     string `json:"message,omitempty" jsonschema:"the result or the error"`
}

// operations holds the work agents may need minutes for, longer than a tool
// call can take.
var operations = newOperationStore()

type operation struct {
	id            string
	userID        string
	applicationID string

	// done is closed once the fields below are set, they must not be read before.
	done       chan struct{}
	finishedAt time.Time
	message    string
	err        error
}

func (o *operation) finished() bool {
	select {
	case <-o.done:
		return true
	default:
		return false
	}
}

// wait returns the state of the operation once it finished or the wait is over.
func (o *operation) wait(ctx context.Context) operationOutput {
	timer := time.NewTimer(operationWait)
	defer timer.Stop()
	select {
	case <-o.done:
	case <-timer.C:
	case <-ctx.Done():
	}

	output := operationOutput{OperationId: o.id, Status: operationRunning}
	if o.finished() {
		output.Status, output.Message = operationSucceeded, o.message
		if o.err != nil {
			output.Status, output.Message = operationFailed, o.err.Error()
		}
	}
	return output
}

type operationStore struct {
	mu   sync.Mutex
	byID map[string]*operation
}

func newOperationStore() *operationStore {
	return &operationStore{byID: map[string]*operation{}}
}

func (s *operationStore) add(userID, applicationID string) (*operation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	running := 0
	for id, op := range s.byID {
		switch {
		case !op.finished():
			if op.userID == userID {
				running++
			}
		case now().Sub(op.finishedAt) > operationTTL:
			delete(s.byID, id)
		}
	}
	if running >= maxRunningOperationsPerUser {
		return nil, false
	}
	op := &operation{id: uuid.NewString(), userID: userID, applicationID: applicationID, done: make(chan struct{})}
	s.byID[op.id] = op
	return op, true
}

func (s *operationStore) get(id string) (*operation, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	op, ok := s.byID[id]
	return op, ok
}

// runOperation runs work for up to timeout, even after the call was answered,
// and waits a while for its result. A failure within the wait is returned as
// the error of the tool. work gets a copy of the request for the audit log,
// as Gin reuses the original for other requests.
func (c *caller) runOperation(ctx context.Context, applicationID string, timeout time.Duration, work func(ctx context.Context, request *gin.Context) (string, error)) (operationOutput, error) {
	op, ok := operations.add(c.user.Id, applicationID)
	if !ok {
		return operationOutput{}, errTooManyCalls
	}

	detachedCtx := context.WithoutCancel(ctx)
	request := c.request.Copy()
	// The audit entry is also written after a timeout, so its context has no deadline.
	request.Request = request.Request.WithContext(detachedCtx)

	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				Log.Error().Str("applicationId", applicationID).Str("panic", fmt.Sprint(recovered)).Bytes("stack", debug.Stack()).Msg("operation panicked")
				op.err = errInternal
			}
			op.finishedAt = now()
			close(op.done)
		}()
		workCtx, cancel := context.WithTimeout(detachedCtx, timeout)
		defer cancel()
		op.message, op.err = work(workCtx, request)
	}()

	output := op.wait(ctx)
	if output.Status == operationFailed {
		return operationOutput{}, errors.New(output.Message)
	}
	return output, nil
}

func (c *caller) getOperation(ctx context.Context, _ *mcp.CallToolRequest, in operationInput) (*mcp.CallToolResult, operationOutput, error) {
	op, ok := operations.get(in.OperationId)
	if !ok || op.userID != c.user.Id {
		return nil, operationOutput{}, errOperationNotFound
	}
	// Another token of the user may not be allowed to use the application.
	if !c.perms.Can(models.ResourceApplication, models.ActionDeploy, op.applicationID) {
		seclog.Warn(c.request, seclog.AccessDenied, "reason", "insufficient_permissions",
			"resource", string(models.ResourceApplication), "action", string(models.ActionDeploy), "resource_id", op.applicationID)
		return nil, operationOutput{}, errOperationNotFound
	}
	return nil, op.wait(ctx), nil
}

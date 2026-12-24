package mcpserver

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/OrcaCD/orca-cd/internal/hub/rbac"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/serviceactions"
	"github.com/gin-gonic/gin"
)

func useOperations(t *testing.T, wait time.Duration) {
	t.Helper()
	previousWait, previousOperations := operationWait, operations
	operationWait, operations = wait, newOperationStore()
	t.Cleanup(func() { operationWait, operations = previousWait, previousOperations })
}

func operationCaller() *caller {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/mcp", nil)
	return &caller{user: testUser(), perms: rbac.Admin(), request: c}
}

// Stopping slow containers takes longer than a tool call can.
func TestOperation_ContinuesAfterTheCallWasAnswered(t *testing.T) {
	setupTestDB(t)
	useOperations(t, 50*time.Millisecond)
	app := seedApplication(t, "web")
	stop := make(chan struct{})
	connectAgent(t, app.AgentId, []string{serviceactions.Capability}, func(a *fakeAgent, msg *messages.ServerMessage) {
		<-stop
		req := msg.GetServiceActionRequest()
		a.hub.ResolveServiceActionResult(app.AgentId, &messages.ServiceActionResult{RequestId: req.GetRequestId(), ApplicationId: req.GetApplicationId(), Success: true})
	})

	session := connect(t, testUser(), rbac.Admin())
	var out operationOutput
	if errText := callTool(t, session, "run_service_action", map[string]any{"applicationId": app.Id, "action": "stop"}, &out); errText != "" {
		t.Fatalf("run_service_action failed: %s", errText)
	}
	if out.Status != operationRunning || out.OperationId == "" {
		t.Fatalf("expected a running operation, got %+v", out)
	}
	args := map[string]any{"operationId": out.OperationId}

	otherUser := connect(t, &models.User{Id: "user-2", Name: "Other"}, rbac.Admin())
	if errText := callTool(t, otherUser, "get_operation", args, nil); errText != errOperationNotFound.Error() {
		t.Errorf("another user got %q, want %q", errText, errOperationNotFound.Error())
	}
	otherToken := connect(t, testUser(), rbac.New([]models.RolePermission{grant(models.ResourceApplication, models.ActionDeploy, "app-2")}))
	if errText := callTool(t, otherToken, "get_operation", args, nil); errText != errOperationNotFound.Error() {
		t.Errorf("a token without the application got %q, want %q", errText, errOperationNotFound.Error())
	}

	close(stop)
	op, _ := operations.get(out.OperationId)
	<-op.done
	if errText := callTool(t, session, "get_operation", args, &out); errText != "" {
		t.Fatalf("get_operation failed: %s", errText)
	}
	if out.Status != operationSucceeded || out.Message != "services stopped" {
		t.Errorf("unexpected result: %+v", out)
	}
	if got := auditEvents(t, app.Id); !slices.Equal(got, []string{"stopped-services"}) {
		t.Errorf("audit events = %v", got)
	}
}

func TestOperation_LimitsRunningOnes(t *testing.T) {
	useOperations(t, time.Millisecond)
	c := operationCaller()
	finish := make(chan struct{})
	work := func(context.Context, *gin.Context) (string, error) {
		<-finish
		return "done", nil
	}

	started := make([]operationOutput, 0, maxRunningOperationsPerUser)
	for range maxRunningOperationsPerUser {
		out, err := c.runOperation(t.Context(), "app", time.Minute, work)
		if err != nil {
			t.Fatalf("runOperation() error = %v", err)
		}
		started = append(started, out)
	}
	if _, err := c.runOperation(t.Context(), "app", time.Minute, work); !errors.Is(err, errTooManyCalls) {
		t.Errorf("error = %v, want %v", err, errTooManyCalls)
	}

	close(finish)
	for _, out := range started {
		op, _ := operations.get(out.OperationId)
		<-op.done
	}
	previousNow := now
	now = func() time.Time { return time.Now().Add(operationTTL + time.Minute) }
	t.Cleanup(func() { now = previousNow })
	if _, ok := operations.add(c.user.Id, "app"); !ok {
		t.Fatal("expected a free slot once the operations finished")
	}
	if _, ok := operations.get(started[0].OperationId); ok {
		t.Error("expected the old result to be dropped")
	}
}

// The work runs on its own goroutine, where guardTool can't recover a panic.
func TestOperation_RecoversPanics(t *testing.T) {
	useOperations(t, 5*time.Second)
	_, err := operationCaller().runOperation(t.Context(), "app", time.Minute, func(context.Context, *gin.Context) (string, error) {
		panic("boom")
	})
	if err == nil || err.Error() != errInternal.Error() {
		t.Errorf("error = %v, want %v", err, errInternal)
	}
}

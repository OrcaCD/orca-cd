package agent

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	agentdocker "github.com/OrcaCD/orca-cd/internal/agent/docker"
	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/serviceactions"
	"github.com/OrcaCD/orca-cd/internal/shared/wscrypto"
	"github.com/rs/zerolog"
)

var _ serviceController = (*agentdocker.Client)(nil)

type stubServiceController struct {
	stubDeployer

	mu       sync.Mutex
	appID    string
	action   messages.ServiceAction
	services []string
	calls    int
	deadline time.Time
	err      error
}

func (d *stubServiceController) RunServiceAction(ctx context.Context, appID string, action messages.ServiceAction, services []string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.calls++
	d.appID, d.action, d.services = appID, action, services
	d.deadline, _ = ctx.Deadline()
	return d.err
}

func TestExecuteServiceAction_Success(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	controller := &stubServiceController{}

	executeServiceAction(t.Context(), sender, controller, &messages.ServiceActionRequest{
		RequestId:     "req-1",
		ApplicationId: "app-1",
		Action:        messages.ServiceAction_SERVICE_ACTION_RESTART,
		Services:      []string{"web"},
	})

	result := receiveMessage(t, sender).GetServiceActionResult()
	if result == nil || !result.Success || result.RequestId != "req-1" || result.ApplicationId != "app-1" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if controller.appID != "app-1" || controller.action != messages.ServiceAction_SERVICE_ACTION_RESTART || !slices.Equal(controller.services, []string{"web"}) {
		t.Errorf("RunServiceAction(%q, %v, %v)", controller.appID, controller.action, controller.services)
	}
	if remaining := time.Until(controller.deadline); remaining <= 0 || remaining > serviceactions.Timeout {
		t.Errorf("expected a deadline within %s, got %s", serviceactions.Timeout, remaining)
	}
}

func TestExecuteServiceAction_Error(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	controller := &stubServiceController{err: errors.New(`the application has no service "db"`)}

	executeServiceAction(t.Context(), sender, controller, &messages.ServiceActionRequest{RequestId: "req-1", ApplicationId: "app-1"})

	result := receiveMessage(t, sender).GetServiceActionResult()
	if result.Success || result.ErrorMessage != `the application has no service "db"` {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestExecuteServiceAction_LogsWhenTheResultCannotBeSent(t *testing.T) {
	origLog := Log
	t.Cleanup(func() { Log = origLog })
	var logs bytes.Buffer
	Log = zerolog.New(&logs)
	sender := &stubSender{err: errors.New("connection closed")}

	executeServiceAction(t.Context(), sender, &stubServiceController{}, &messages.ServiceActionRequest{RequestId: "req-1", ApplicationId: "app-1"})

	if !strings.Contains(logs.String(), "failed to send service action result") || !strings.Contains(logs.String(), "connection closed") {
		t.Errorf("expected the send failure to be logged, got %s", logs.String())
	}
}

func TestExecuteServiceAction_UnsupportedDeployer(t *testing.T) {
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}

	executeServiceAction(t.Context(), sender, &stubDeployer{}, &messages.ServiceActionRequest{RequestId: "req-1", ApplicationId: "app-1"})

	result := receiveMessage(t, sender).GetServiceActionResult()
	if result.Success || result.ErrorMessage != errServiceActionsUnsupported {
		t.Errorf("unexpected result: %+v", result)
	}
}

func TestExecuteServiceAction_RejectsWhenApplicationIsBusy(t *testing.T) {
	serviceActionLockWaitTimeout = 50 * time.Millisecond
	t.Cleanup(func() { serviceActionLockWaitTimeout = serviceactions.LockWaitTimeout })

	lock := lockForApplication("app-busy")
	lock.Lock()
	defer lock.Unlock()

	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	controller := &stubServiceController{}
	go executeServiceAction(t.Context(), sender, controller, &messages.ServiceActionRequest{RequestId: "req-1", ApplicationId: "app-busy"})

	result := receiveMessage(t, sender).GetServiceActionResult()
	if result.Success || !strings.Contains(result.ErrorMessage, "busy") {
		t.Fatalf("expected a busy error, got %+v", result)
	}
	controller.mu.Lock()
	defer controller.mu.Unlock()
	if controller.calls != 0 {
		t.Errorf("expected no calls, got %d", controller.calls)
	}
}

func TestHandleServerMessage_DispatchesServiceAction(t *testing.T) {
	session, err := wscrypto.NewSession(make([]byte, 32), wscrypto.RoleAgent)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	env, err := newHubTestSession(t).Encrypt(&messages.ServerMessage{Payload: &messages.ServerMessage_ServiceActionRequest{
		ServiceActionRequest: &messages.ServiceActionRequest{RequestId: "req-1", ApplicationId: "app-1", Action: messages.ServiceAction_SERVICE_ACTION_STOP},
	}})
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	sender := &stubSender{sent: make(chan *messages.ClientMessage, 1)}
	controller := &stubServiceController{}

	handleServerMessage(t.Context(), &messages.ServerMessage{
		Payload: &messages.ServerMessage_EncryptedPayload{EncryptedPayload: env},
	}, session, sender, controller, nil, newStreamManager())

	if result := receiveMessage(t, sender).GetServiceActionResult(); result == nil || !result.Success || result.RequestId != "req-1" {
		t.Fatalf("unexpected result: %+v", result)
	}
}

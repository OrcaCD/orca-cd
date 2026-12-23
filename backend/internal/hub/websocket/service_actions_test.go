package websocket

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/OrcaCD/orca-cd/internal/shared/wscrypto"
)

func TestRunServiceAction_RoundTrip(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	client := registerEnvTestClient(t, h)

	done := make(chan *messages.ServiceActionResult, 1)
	go func() {
		result, err := h.RunServiceAction(context.Background(), "agent-1", "app-1", messages.ServiceAction_SERVICE_ACTION_STOP, []string{"web"})
		if err != nil {
			t.Errorf("RunServiceAction: %v", err)
		}
		done <- result
	}()

	req := receiveServerMessage(t, client).GetServiceActionRequest()
	if req == nil {
		t.Fatal("expected ServiceActionRequest")
	}
	if req.ApplicationId != "app-1" || req.Action != messages.ServiceAction_SERVICE_ACTION_STOP || !slices.Equal(req.Services, []string{"web"}) {
		t.Fatalf("unexpected request: %+v", req)
	}

	if !h.ResolveServiceActionResult("agent-1", &messages.ServiceActionResult{RequestId: req.RequestId, ApplicationId: "app-1", Success: true}) {
		t.Fatal("expected ResolveServiceActionResult to find the waiting caller")
	}

	select {
	case result := <-done:
		if result == nil || !result.Success {
			t.Fatalf("unexpected result: %+v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("RunServiceAction did not return")
	}
}

func TestRunServiceAction_IgnoresResultOfAnotherApplication(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	client := registerEnvTestClient(t, h)

	go func() {
		_, _ = h.RunServiceAction(t.Context(), "agent-1", "app-1", messages.ServiceAction_SERVICE_ACTION_START, nil)
	}()
	req := receiveServerMessage(t, client).GetServiceActionRequest()

	if h.ResolveServiceActionResult("agent-1", &messages.ServiceActionResult{RequestId: req.RequestId, ApplicationId: "app-2", Success: true}) {
		t.Fatal("a result for another application must not resolve the request")
	}
}

func TestRunServiceAction_AgentDisconnects(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	client := registerEnvTestClient(t, h)

	errs := make(chan error, 1)
	go func() {
		_, err := h.RunServiceAction(context.Background(), "agent-1", "app-1", messages.ServiceAction_SERVICE_ACTION_RESTART, nil)
		errs <- err
	}()
	receiveServerMessage(t, client)
	h.abortPendingRequests(client)

	select {
	case err := <-errs:
		if !errors.Is(err, ErrAgentOffline) {
			t.Fatalf("error = %v, want ErrAgentOffline", err)
		}
	case <-time.After(time.Second):
		t.Fatal("RunServiceAction did not return")
	}
}

func TestRunServiceAction_AgentOffline(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)

	if _, err := h.RunServiceAction(context.Background(), "missing", "app-1", messages.ServiceAction_SERVICE_ACTION_START, nil); !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("error = %v, want ErrAgentOffline", err)
	}
}

func TestHandleClientMessage_ResolvesServiceAction(t *testing.T) {
	log := testLogger()
	h := NewHub(&log)
	previous := DefaultHub
	DefaultHub = h
	t.Cleanup(func() { DefaultHub = previous })
	client := registerEnvTestClient(t, h)
	session, err := wscrypto.NewSession(make([]byte, 32), wscrypto.RoleHub)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	client.session = session

	done := make(chan *messages.ServiceActionResult, 1)
	go func() {
		result, err := h.RunServiceAction(t.Context(), "agent-1", "app-1", messages.ServiceAction_SERVICE_ACTION_STOP, nil)
		if err != nil {
			t.Errorf("RunServiceAction: %v", err)
		}
		done <- result
	}()
	req := receiveServerMessage(t, client).GetServiceActionRequest()

	agentSession := newAgentTestSession(t)
	// The unknown request must be dropped without affecting the waiting one.
	for _, requestID := range []string{"unknown", req.RequestId} {
		env, err := agentSession.Encrypt(&messages.ClientMessage{Payload: &messages.ClientMessage_ServiceActionResult{
			ServiceActionResult: &messages.ServiceActionResult{RequestId: requestID, ApplicationId: "app-1", Success: true},
		}})
		if err != nil {
			t.Fatalf("Encrypt: %v", err)
		}
		handleClientMessage(t.Context(), client, &messages.ClientMessage{
			Payload: &messages.ClientMessage_EncryptedPayload{EncryptedPayload: env},
		}, &log)
	}

	select {
	case result := <-done:
		if result == nil || result.RequestId != req.RequestId || !result.Success {
			t.Fatalf("unexpected result: %+v", result)
		}
	case <-time.After(time.Second):
		t.Fatal("RunServiceAction did not return")
	}
}

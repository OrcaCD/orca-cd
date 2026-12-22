package websocket

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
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

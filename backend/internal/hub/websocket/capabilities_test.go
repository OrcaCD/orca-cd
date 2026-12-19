package websocket

import (
	"testing"
	"time"

	"github.com/rs/zerolog"
)

// An agent that just connected is waited for until its AgentInfo arrives,
// instead of counting as an agent without the capability.
func TestLacksCapability_WaitsForAgentInfo(t *testing.T) {
	nop := zerolog.Nop()
	h := NewHub(&nop)
	if h.LacksCapability("missing", CapabilitySelectiveImageUpdates) {
		t.Error("expected an agent that isn't connected not to lack the capability")
	}

	c, err := h.Register("agent-1", nil)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	go func() {
		time.Sleep(2 * capabilityPollInterval)
		c.SetCapabilities([]string{CapabilitySelectiveImageUpdates})
	}()
	if h.LacksCapability("agent-1", CapabilitySelectiveImageUpdates) {
		t.Error("expected the capability from the AgentInfo that arrived")
	}

	old, err := h.Register("agent-2", nil)
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	old.connectedAt = time.Now().Add(-capabilityReportGrace)
	if !h.LacksCapability("agent-2", CapabilitySelectiveImageUpdates) {
		t.Error("expected an agent without AgentInfo after the grace period to lack the capability")
	}
}

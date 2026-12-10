package websocket

import (
	"slices"
	"testing"
	"time"

	messages "github.com/OrcaCD/orca-cd/internal/proto"
	"github.com/rs/zerolog"
)

func TestHubStats_NilHub(t *testing.T) {
	var nilHub *Hub
	stats := nilHub.Stats()
	if stats.MaxStreamsPerAgent != maxStreamsPerAgent {
		t.Errorf("expected MaxStreamsPerAgent=%d, got %d", maxStreamsPerAgent, stats.MaxStreamsPerAgent)
	}
	if missing := nilHub.ConnectedAgentsMissingCapability(CapabilityContainerMonitoring); missing != nil {
		t.Errorf("expected nil missing capabilities, got %v", missing)
	}
}

func TestHubStats_CountsConnectionsStreamsPendingAndDrops(t *testing.T) {
	nop := zerolog.Nop()
	h := NewHub(&nop)
	t.Cleanup(h.Shutdown)

	c1, err := h.Register("agent-1", nil)
	if err != nil {
		t.Fatalf("Register agent-1: %v", err)
	}
	c2, err := h.Register("agent-2", nil)
	if err != nil {
		t.Fatalf("Register agent-2: %v", err)
	}
	c1.SetCapabilities([]string{CapabilityContainerMonitoring})

	// Mark a third client closing so it is excluded from ConnectedAgents.
	c3, err := h.Register("agent-3", nil)
	if err != nil {
		t.Fatalf("Register agent-3: %v", err)
	}
	c3.closing.Store(true)

	// Fill c2's send buffer and trigger drops via both Send and Broadcast.
	c2.Send = make(chan *messages.ServerMessage, 1)
	if !h.Send("agent-2", &messages.ServerMessage{}) {
		t.Fatal("expected first Send to succeed")
	}
	if h.Send("agent-2", &messages.ServerMessage{}) {
		t.Fatal("expected second Send to drop when buffer is full")
	}
	h.Broadcast(&messages.ServerMessage{})

	h.streamMu.Lock()
	h.streams["s1"] = &streamEntry{agentID: "agent-1", kind: streamKindLogs}
	h.streams["s2"] = &streamEntry{agentID: "agent-1", kind: streamKindStats}
	h.streams["s3"] = &streamEntry{agentID: "agent-2", kind: streamKindLogs}
	h.streamMu.Unlock()

	h.deleteMu.Lock()
	h.pendingDeletes["d1"] = pendingDelete{}
	h.deleteMu.Unlock()

	h.requestMu.Lock()
	h.pendingEnvLists["e1"] = pendingRequest[*messages.EnvListResult]{}
	h.pendingContainerInspects["i1"] = pendingRequest[*messages.ContainerInspectResult]{}
	h.pendingContainerInspects["i2"] = pendingRequest[*messages.ContainerInspectResult]{}
	h.requestMu.Unlock()

	stats := h.Stats()
	if stats.ConnectedAgents != 2 {
		t.Errorf("ConnectedAgents = %d, want 2", stats.ConnectedAgents)
	}
	if stats.LogStreams != 2 || stats.StatsStreams != 1 {
		t.Errorf("streams = %d log / %d stats, want 2 / 1", stats.LogStreams, stats.StatsStreams)
	}
	if stats.BusiestAgentStreams != 2 {
		t.Errorf("BusiestAgentStreams = %d, want 2", stats.BusiestAgentStreams)
	}
	if stats.PendingDeletes != 1 || stats.PendingEnvLists != 1 || stats.PendingContainerInspects != 2 {
		t.Errorf("unexpected pending RPC counts: %+v", stats)
	}
	if stats.DroppedMessages != 2 {
		t.Errorf("DroppedMessages = %d, want 2", stats.DroppedMessages)
	}

	// Newly connected agent-2 has not reported capabilities yet, so it is skipped during grace.
	if missing := h.ConnectedAgentsMissingCapability(CapabilityContainerMonitoring); len(missing) != 0 {
		t.Errorf("expected freshly connected agent to be skipped during grace, got %v", missing)
	}

	// Once past the grace period without reporting capabilities, agent-2 is flagged.
	c2.connectedAt = time.Now().Add(-capabilityReportGrace - time.Second)
	missing := h.ConnectedAgentsMissingCapability(CapabilityContainerMonitoring)
	if !slices.Equal(missing, []string{"agent-2"}) {
		t.Errorf("ConnectedAgentsMissingCapability = %v, want [agent-2]", missing)
	}

	// An agent that explicitly reported an empty capability list is flagged immediately.
	c4, err := h.Register("agent-4", nil)
	if err != nil {
		t.Fatalf("Register agent-4: %v", err)
	}
	c4.SetCapabilities([]string{})
	missing = h.ConnectedAgentsMissingCapability(CapabilityContainerMonitoring)
	if !slices.Equal(missing, []string{"agent-2", "agent-4"}) {
		t.Errorf("ConnectedAgentsMissingCapability = %v, want [agent-2 agent-4]", missing)
	}
}

package websocket

import (
	"slices"
	"time"
)

// CapabilityContainerMonitoring is advertised by agents that can list, inspect
// and stream logs and stats of an application's containers.
const CapabilityContainerMonitoring = "container-monitoring"

// CapabilityAgentLogs is advertised by agents that can stream logs from their
// own Docker container.
const CapabilityAgentLogs = "agent-logs"

// CapabilityImageCheck is advertised by agents that can check the images of an
// application without pulling them.
const CapabilityImageCheck = "image-check"

// CapabilitySelectiveImageUpdates is advertised by agents that only update the
// services an image pull names and leave services without automatic updates as
// they are. Older agents would update every service.
const CapabilitySelectiveImageUpdates = "selective-image-updates"

const (
	maxReportedCapabilities     = 32
	maxReportedCapabilityLength = 64
)

func (c *Client) SetCapabilities(reported []string) {
	if len(reported) > maxReportedCapabilities {
		reported = reported[:maxReportedCapabilities]
	}
	capabilities := make([]string, 0, len(reported))
	for _, capability := range reported {
		if len(capability) <= maxReportedCapabilityLength {
			capabilities = append(capabilities, capability)
		}
	}
	c.capabilities.Store(&capabilities)
}

func (c *Client) Capabilities() []string {
	capabilities := c.capabilities.Load()
	if capabilities == nil {
		return []string{}
	}
	return slices.Clone(*capabilities)
}

func (c *Client) hasCapability(capability string) bool {
	capabilities := c.capabilities.Load()
	return capabilities != nil && slices.Contains(*capabilities, capability)
}

func (h *Hub) HasCapability(agentID, capability string) bool {
	c, ok := h.GetClient(agentID)
	return ok && c.hasCapability(capability)
}

// capabilityPollInterval is how often LacksCapability looks for the
// capabilities of an agent that just connected.
const capabilityPollInterval = 50 * time.Millisecond

// LacksCapability reports whether the agent is connected without advertising
// the capability. An agent that just connected and hasn't sent its AgentInfo
// yet is waited for, at most until capabilityReportGrace after it connected.
func (h *Hub) LacksCapability(agentID, capability string) bool {
	for {
		c, ok := h.GetClient(agentID)
		if !ok {
			return false
		}
		remaining := capabilityReportGrace - time.Since(c.connectedAt)
		if c.capabilities.Load() != nil || remaining <= 0 {
			return !c.hasCapability(capability)
		}
		time.Sleep(min(remaining, capabilityPollInterval))
	}
}

func (h *Hub) Capabilities(agentID string) []string {
	c, ok := h.GetClient(agentID)
	if !ok {
		return []string{}
	}
	return c.Capabilities()
}

import { AgentStatus } from "./agents";
import { m } from "./paraglide/messages";
import type { StatusIndicator } from "./status-tone";

export const agentIndicators: Record<AgentStatus, StatusIndicator> = {
	[AgentStatus.Online]: { label: () => m.statusOnline(), tone: "ok" },
	// Connected to the hub, but it cannot reach the Docker daemon
	[AgentStatus.Error]: { label: () => m.statusError(), tone: "warning" },
	[AgentStatus.Offline]: { label: () => m.statusOffline(), tone: "error" },
};

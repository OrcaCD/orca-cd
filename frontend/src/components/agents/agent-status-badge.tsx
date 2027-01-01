import { StatusBadge } from "@/components/status-badge";
import { AgentStatus } from "@/lib/agents";
import { m } from "@/lib/paraglide/messages";
import type { StatusIndicator } from "@/lib/status-tone";

const agentIndicators: Record<AgentStatus, StatusIndicator> = {
	[AgentStatus.Online]: { label: () => m.statusOnline(), tone: "ok" },
	[AgentStatus.Error]: { label: () => m.statusError(), tone: "error" },
	[AgentStatus.Offline]: { label: () => m.statusOffline(), tone: "unknown" },
};

export function AgentStatusBadge({ status }: { status: AgentStatus }) {
	return (
		<StatusBadge
			status={agentIndicators[status]}
			hint={status === AgentStatus.Error ? m.agentStatusErrorDescription() : undefined}
		/>
	);
}

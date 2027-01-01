import { StatusBadge } from "@/components/status-badge";
import { agentIndicators } from "@/lib/agent-status";
import { AgentStatus } from "@/lib/agents";
import { m } from "@/lib/paraglide/messages";

export function AgentStatusBadge({ status }: { status: AgentStatus }) {
	return (
		<StatusBadge
			status={agentIndicators[status]}
			hint={status === AgentStatus.Error ? m.agentStatusErrorDescription() : undefined}
		/>
	);
}

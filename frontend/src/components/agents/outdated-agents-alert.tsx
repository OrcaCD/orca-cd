import { StatusAlert } from "@/components/alerts/status-alert";
import { AgentVersionStatus, type Agent } from "@/lib/agents";
import { m } from "@/lib/paraglide/messages";

export default function OutdatedAgentsAlert({ agents }: { agents: Agent[] }) {
	if (agents.some((agent) => agent.versionStatus === AgentVersionStatus.Incompatible)) {
		return (
			<StatusAlert tone="error" title={m.unsupportedAgentsAlertTitle()}>
				{m.unsupportedAgentsAlertDescription()}
			</StatusAlert>
		);
	}

	if (agents.some((agent) => agent.versionStatus === AgentVersionStatus.Outdated)) {
		return (
			<StatusAlert tone="warning" title={m.outdatedAgentsAlertTitle()}>
				{m.outdatedAgentsAlertDescription()}
			</StatusAlert>
		);
	}

	return null;
}

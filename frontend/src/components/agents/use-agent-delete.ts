import { toastError } from "@/components/toast-error";
import { toast } from "@/components/ui/toast";
import { deleteAgent, type Agent } from "@/lib/agents";
import { m } from "@/lib/paraglide/messages";
import { useCanOnApplicationsOf } from "@/hooks/use-can-on-applications-of";
import { usePermissions } from "@/lib/permissions";

export function useAgentDelete(agent: Agent | undefined) {
	const { can } = usePermissions();
	const canOnApplicationsOf = useCanOnApplicationsOf("agentId");
	// Its applications are deleted with it
	const canDelete =
		agent !== undefined &&
		can("agent", "delete", agent.id) &&
		canOnApplicationsOf(agent.id, "delete", agent.appsCount);

	/** Resolves to whether the agent was deleted. */
	async function remove(): Promise<boolean> {
		if (!agent) {
			return false;
		}
		try {
			await deleteAgent(agent.id);
			toast.add({ type: "success", title: m.agentDeleted({ name: agent.name }) });
			return true;
		} catch (err) {
			toastError(err, m.failedDeleteAgent());
			return false;
		}
	}

	return { canDelete, remove };
}

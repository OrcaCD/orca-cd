import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { KeyRound, Settings } from "lucide-react";
import AgentUpdateDialog from "@/components/agents/agent-update-dialog";
import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import { RelativeTime } from "@/components/relative-time";
import { AgentStatus, deleteAgent, type Agent } from "@/lib/agents";
import { useCanOnApplicationsOf, usePermissions } from "@/lib/permissions";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { toast } from "@/components/ui/toast";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";
import { AgentUpdateMenuItem } from "./agent-update-button";
import {
	DeleteResourceItem,
	ResourceIdentity,
	ResourceMenu,
} from "@/components/resources/resource-actions";

function ConnectionStatus({ agent }: { agent: Agent }) {
	if (agent.status === AgentStatus.Offline) {
		return (
			<span className="flex items-center gap-1.5">
				<span className="size-2 shrink-0 rounded-full bg-red-500" />
				<span className="text-red-600 dark:text-red-400">{m.statusOffline()}</span>
				<span className="truncate">
					·{" "}
					<RelativeTime
						className="relative"
						value={agent.lastSeen}
						format={(time) => m.applicationsAgentsLastSeen({ time })}
						fallback={m.applicationsAgentsNeverSeen()}
					/>
				</span>
			</span>
		);
	}

	// An agent in the error state is connected to the hub, but cannot reach the Docker daemon.
	const dockerUnreachable = agent.status === AgentStatus.Error;
	return (
		<span className="flex items-center gap-1.5">
			<span className="relative flex size-2 shrink-0">
				<span
					className={cn(
						"relative inline-flex size-2 rounded-full",
						dockerUnreachable ? "bg-amber-500" : "bg-emerald-500",
					)}
				/>
			</span>
			<span className="text-emerald-700 dark:text-emerald-400">{m.statusOnline()}</span>
			{dockerUnreachable ? (
				<InfoTooltip>
					<InfoTooltipTrigger
						render={<span />}
						className="relative z-10 cursor-help truncate text-amber-700 dark:text-amber-400"
					>
						· {m.applicationsAgentsDockerUnreachable()}
					</InfoTooltipTrigger>
					<InfoTooltipContent>{m.agentStatusErrorDescription()}</InfoTooltipContent>
				</InfoTooltip>
			) : null}
		</span>
	);
}

export function AgentIdentity({ agent, card = false }: { agent: Agent; card?: boolean }) {
	return (
		<ResourceIdentity
			name={agent.name}
			card={card}
			details={{ to: "/agents/$id", id: agent.id }}
			icon={<StaticLucideIcon name={agent.icon} className="size-5" />}
			subtitle={card && <ConnectionStatus agent={agent} />}
		/>
	);
}

export function AgentActions({ agent }: { agent: Agent }) {
	const { can } = usePermissions();
	const [updateOpen, setUpdateOpen] = useState(false);
	const canOnApplicationsOf = useCanOnApplicationsOf("agentId");
	const canUpdate = can("agent", "update", agent.id);
	// Its applications are deleted with it
	const canDelete =
		can("agent", "delete", agent.id) && canOnApplicationsOf(agent.id, "delete", agent.appsCount);

	async function handleDelete() {
		try {
			await deleteAgent(agent.id);
			const agentIdentifier = agent.name.trim() || agent.id;
			toast.add({ type: "success", title: m.agentDeleted({ name: agentIdentifier }) });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedDeleteAgent(),
			});
		}
	}

	const params = { id: agent.id };
	return (
		<>
			<ResourceMenu name={agent.name} details={{ to: "/agents/$id", id: agent.id }}>
				<AgentUpdateMenuItem agent={agent} onSelect={() => setUpdateOpen(true)} />
				<DropdownMenuItem
					render={
						<Link to="/agents/$id/settings/general" params={params}>
							<Settings />
							{m.settings()}
						</Link>
					}
				/>
				{canUpdate && (
					<DropdownMenuItem
						render={
							<Link to="/agents/$id/settings/token" params={params}>
								<KeyRound />
								{m.rotateToken()}
							</Link>
						}
					/>
				)}
				{canDelete && (
					<DeleteResourceItem
						onConfirm={handleDelete}
						title={m.deleteAgentCardTitle()}
						description={m.deleteAgentCardDescription({ name: agent.name })}
					/>
				)}
			</ResourceMenu>
			{updateOpen ? <AgentUpdateDialog agent={agent} open onOpenChange={setUpdateOpen} /> : null}
		</>
	);
}

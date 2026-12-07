import { RelativeTime } from "@/components/relative-time";
import { Link } from "@tanstack/react-router";
import type { ColumnDef } from "@tanstack/react-table";
import { ArrowRight, MoreHorizontal, Trash2 } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
	DropdownMenuGroup,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { DialogDropdownMenu, DialogDropdownMenuContent } from "@/components/dialog-dropdown-menu";
import { DataTableColumnHeader } from "../data-table-column-header";
import { m } from "@/lib/paraglide/messages";
import { useCanOnApplicationsOf, usePermissions } from "@/lib/permissions";
import { deleteAgent, type Agent } from "@/lib/agents";
import UpsertAgentDialog from "@/components/dialogs/upsert-agent";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import { toast } from "@/components/ui/toast";
import { AgentStatusBadge } from "@/components/badges/agent-status-badge";
import { AgentVersionBadge } from "@/components/badges/agent-version-badge";
import RotateAgentTokenDialog from "@/components/dialogs/rotate-agent-token";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import { dataTableFeatures } from "../table-features";

export const columns: ColumnDef<typeof dataTableFeatures, Agent>[] = [
	{
		accessorKey: "name",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnName()} />;
		},
		cell: ({ row }) => {
			const { id, name, icon } = row.original;

			return (
				<Link
					to="/agents/$id"
					params={{ id }}
					className="group flex flex-row items-center gap-3 outline-none focus-visible:underline"
				>
					<div className="flex h-10 w-10 items-center justify-center rounded-lg bg-primary/10">
						<StaticLucideIcon name={icon} className="h-5 w-5 text-primary" />
					</div>

					<div>
						<p className="font-medium underline-offset-2 group-hover:text-primary group-hover:underline">
							{name}
						</p>
					</div>
				</Link>
			);
		},
	},
	{
		accessorKey: "status",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnStatus()} />;
		},
		cell: ({ row }) => {
			const agent = row.original;
			return <AgentStatusBadge status={agent.status} />;
		},
	},
	{
		accessorKey: "appsCount",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnAppsCount()} />;
		},
		cell: ({ row }) => {
			const agent = row.original;
			return agent.appsCount ?? 0;
		},
	},
	{
		accessorKey: "version",
		sortFn: "alphanumeric",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnAgentVersion()} />;
		},
		cell: ({ row }) => {
			const agent = row.original;
			return <AgentVersionBadge version={agent.version} status={agent.versionStatus} />;
		},
	},
	{
		accessorKey: "dockerVersion",
		sortFn: "alphanumeric",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnDockerVersion()} />;
		},
		cell: ({ row }) => {
			const agent = row.original;
			return agent.dockerVersion ?? m.notAvailableShort();
		},
	},
	{
		accessorKey: "lastSeen",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnLastSeen()} />;
		},
		cell: ({ row }) => {
			const agent = row.original;
			return <RelativeTime value={agent.lastSeen} />;
		},
	},
	{
		accessorKey: "createdAt",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnCreatedAt()} />;
		},
		cell: ({ row }) => {
			const agent = row.original;
			return <RelativeTime value={agent.createdAt} />;
		},
	},
	{
		accessorKey: "updatedAt",
		header: ({ column }) => {
			return <DataTableColumnHeader column={column} title={m.columnUpdatedAt()} />;
		},
		cell: ({ row }) => {
			const agent = row.original;
			return <RelativeTime value={agent.updatedAt} />;
		},
	},
	{
		id: "actions",
		cell: ({ row }) => <AgentActions agent={row.original} />,
	},
];

function AgentActions({ agent }: { agent: Agent }) {
	const { can } = usePermissions();
	const canOnApplicationsOf = useCanOnApplicationsOf("agentId");
	const canUpdate = can("agent", "update", agent.id);
	// Its applications are deleted with it
	const canDelete =
		can("agent", "delete", agent.id) && canOnApplicationsOf(agent.id, "delete", agent.appsCount);

	const detailsLink = (
		<Link
			to="/agents/$id"
			params={{ id: agent.id }}
			className="flex items-center font-medium hover:text-primary underline underline-offset-2"
		>
			<ArrowRight className="mr-1.5 h-4 w-4" />
			{m.details()}
		</Link>
	);

	if (!canUpdate && !canDelete) {
		return <div className="flex justify-end">{detailsLink}</div>;
	}

	async function handleDelete() {
		try {
			await deleteAgent(agent.id);
			const agentIdentifier = agent?.name?.trim() || agent.id;
			toast.add({ type: "success", title: m.agentDeleted({ name: agentIdentifier }) });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedDeleteAgent(),
			});
		}
	}

	return (
		<div className="flex items-center justify-end gap-2">
			{detailsLink}
			<DialogDropdownMenu>
				<DropdownMenuTrigger
					render={
						<Button variant="ghost" size="icon" className="h-8 w-8">
							<MoreHorizontal className="h-4 w-4" />
							<span className="sr-only">{m.cardActions()}</span>
						</Button>
					}
				></DropdownMenuTrigger>
				<DialogDropdownMenuContent align="end" className="w-fit">
					<DropdownMenuGroup>
						<DropdownMenuLabel>{m.actions()}</DropdownMenuLabel>
						{canUpdate && (
							<>
								<UpsertAgentDialog agent={agent} asDropdownItem />
								<RotateAgentTokenDialog agent={agent} />
							</>
						)}
						{canUpdate && canDelete && <DropdownMenuSeparator />}
						{canDelete && (
							<ConfirmationDialog
								onConfirm={handleDelete}
								title={m.deleteAgentCardTitle()}
								description={m.deleteAgentCardDescription({ name: agent.name })}
								triggerText={
									<>
										<Trash2 className="h-4 w-4" />
										{m.delete()}
									</>
								}
								asDropdownItem
							/>
						)}
					</DropdownMenuGroup>
				</DialogDropdownMenuContent>
			</DialogDropdownMenu>
		</div>
	);
}

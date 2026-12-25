import type { ColumnDef } from "@tanstack/react-table";
import { RelativeTime } from "@/components/relative-time";
import { AgentIdentity, AgentActions } from "@/components/agents/agent-actions";
import { AgentUpdateButton } from "@/components/agents/agent-update-button";
import { AgentStatusBadge } from "@/components/agents/agent-status-badge";
import { AgentVersionBadge } from "@/components/agents/agent-version-badge";
import type { Agent } from "@/lib/agents";
import { m } from "@/lib/paraglide/messages";
import { dataTableFeatures } from "@/components/tables/table-features";

export const columns: ColumnDef<typeof dataTableFeatures, Agent>[] = [
	{
		accessorKey: "name",
		header: m.columnName(),
		cell: ({ row }) => <AgentIdentity agent={row.original} />,
	},
	{
		accessorKey: "status",
		header: m.columnStatus(),
		cell: ({ row }) => {
			const agent = row.original;
			return <AgentStatusBadge status={agent.status} />;
		},
	},
	{
		accessorKey: "appsCount",
		header: m.columnAppsCount(),
		cell: ({ row }) => {
			const agent = row.original;
			return agent.appsCount ?? 0;
		},
	},
	{
		accessorKey: "version",
		sortFn: "alphanumeric",
		header: m.columnAgentVersion(),
		cell: ({ row }) => {
			const agent = row.original;
			return (
				<div className="flex items-center gap-2">
					<AgentVersionBadge version={agent.version} status={agent.versionStatus} />
					<AgentUpdateButton agent={agent} />
				</div>
			);
		},
	},
	{
		accessorKey: "dockerVersion",
		sortFn: "alphanumeric",
		header: m.columnDockerVersion(),
		cell: ({ row }) => {
			const agent = row.original;
			return agent.dockerVersion ?? m.notAvailableShort();
		},
	},
	{
		accessorKey: "lastSeen",
		header: m.columnLastSeen(),
		cell: ({ row }) => {
			const agent = row.original;
			return <RelativeTime value={agent.lastSeen} />;
		},
	},
	{
		accessorKey: "createdAt",
		header: m.columnCreatedAt(),
		cell: ({ row }) => {
			const agent = row.original;
			return <RelativeTime value={agent.createdAt} />;
		},
	},
	{
		accessorKey: "updatedAt",
		header: m.columnUpdatedAt(),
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

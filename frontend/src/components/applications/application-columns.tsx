import type { ColumnDef } from "@tanstack/react-table";
import { RelativeTime } from "@/components/relative-time";
import {
	ApplicationIdentity,
	ApplicationActions,
} from "@/components/applications/application-actions";
import { ApplicationStatusBadge } from "@/components/applications/application-status-badge";
import { getCatchUpState, type ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { dataTableFeatures } from "@/components/tables/table-features";

export const columns: ColumnDef<typeof dataTableFeatures, ApplicationListItem>[] = [
	{
		accessorKey: "name",
		header: m.columnName(),
		cell: ({ row }) => <ApplicationIdentity app={row.original} />,
	},
	{
		id: "sync status",
		accessorFn: (row) => row.syncStatus,
		header: m.columnSyncStatus(),
		cell: ({ row }) => {
			const app = row.original;
			return (
				<ApplicationStatusBadge
					status={app.syncStatus}
					catchUpState={getCatchUpState(app)}
					type="sync"
				/>
			);
		},
	},
	{
		id: "health status",
		accessorFn: (row) => row.healthStatus,
		header: m.columnHealthStatus(),
		cell: ({ row }) => {
			const app = row.original;
			return <ApplicationStatusBadge status={app.healthStatus} type="health" />;
		},
	},
	{
		id: "commit",
		accessorKey: "commit",
		header: m.columnCommit(),
		cell: ({ row }) => row.original.commit.slice(0, 7),
	},
	{
		id: "repository",
		accessorKey: "repositoryName",
		header: m.columnRepository(),
	},
	{
		id: "agent",
		accessorKey: "agentName",
		header: m.columnAgent(),
	},
	{
		accessorKey: "branch",
		header: m.columnBranch(),
	},
	{
		accessorKey: "path",
		header: m.columnPath(),
	},
	{
		id: "last sync",
		accessorKey: "lastSyncedAt",
		header: m.columnLastSync(),
		cell: ({ row }) => {
			const app = row.original;
			return <RelativeTime value={app.lastSyncedAt} />;
		},
	},
	{
		id: "actions",
		cell: ({ row }) => <ApplicationActions app={row.original} />,
	},
];

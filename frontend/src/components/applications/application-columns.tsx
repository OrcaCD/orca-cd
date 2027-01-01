import type { ColumnDef } from "@tanstack/react-table";
import { RelativeTime } from "@/components/relative-time";
import {
	ApplicationIdentity,
	ApplicationActions,
} from "@/components/applications/application-actions";
import {
	HealthStatusBadge,
	SyncStatusBadge,
} from "@/components/applications/application-status-badge";
import type { ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { dataTableFeatures } from "@/components/tables/table-features";
import { shortCommit } from "@/lib/utils";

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
		cell: ({ row }) => <SyncStatusBadge app={row.original} />,
	},
	{
		id: "health status",
		accessorFn: (row) => row.healthStatus,
		header: m.columnHealthStatus(),
		cell: ({ row }) => <HealthStatusBadge status={row.original.healthStatus} />,
	},
	{
		id: "commit",
		accessorKey: "commit",
		header: m.columnCommit(),
		cell: ({ row }) => shortCommit(row.original.commit),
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
		cell: ({ row }) => <RelativeTime value={row.original.lastSyncedAt} />,
	},
	{
		id: "actions",
		cell: ({ row }) => <ApplicationActions app={row.original} />,
	},
];

import type { ColumnDef } from "@tanstack/react-table";
import { RelativeTime } from "@/components/relative-time";
import {
	RepositoryIdentity,
	RepositoryActions,
	useRepositoryActions,
} from "@/components/repositories/repository-actions";
import { RepositoryStatusBadge } from "@/components/repositories/repository-status-badge";
import { RepositorySyncTypeBadge } from "@/components/repositories/repository-sync-type";
import type { Repository } from "@/lib/repositories";
import { m } from "@/lib/paraglide/messages";
import { dataTableFeatures } from "@/components/tables/table-features";

export const columns: ColumnDef<typeof dataTableFeatures, Repository>[] = [
	{
		accessorKey: "name",
		header: m.columnName(),
		cell: ({ row }) => <RepositoryIdentity repository={row.original} />,
	},
	{
		id: "syncStatus",
		accessorFn: (row) => row.syncStatus,
		header: m.columnStatus(),
		cell: ({ row }) => {
			const syncStatus = row.original.syncStatus;
			return <RepositoryStatusBadge status={syncStatus} />;
		},
	},
	{
		id: "syncType",
		accessorFn: (row) => row.syncType,
		header: m.columnSyncType(),
		cell: ({ row }) => {
			const syncType = row.original.syncType;
			return <RepositorySyncTypeBadge syncType={syncType} />;
		},
	},
	{
		accessorKey: "lastSyncedAt",
		sortFn: (rowA, rowB) => {
			const firstSync = rowA.original.lastSyncedAt
				? new Date(rowA.original.lastSyncedAt).getTime()
				: 0;
			const secondSync = rowB.original.lastSyncedAt
				? new Date(rowB.original.lastSyncedAt).getTime()
				: 0;

			return firstSync - secondSync;
		},
		header: m.columnLastSync(),
		cell: ({ row }) => {
			const lastSyncedAt = row.original.lastSyncedAt;

			return <RelativeTime value={lastSyncedAt} />;
		},
	},
	{
		accessorKey: "authMethod",
		header: m.columnAuthMethod(),
	},
	{
		accessorKey: "appCount",
		header: m.columnApps(),
	},
	{
		accessorKey: "createdAt",
		header: m.columnCreatedAt(),
		cell: ({ row }) => {
			const createdAt = row.original.createdAt;
			return <RelativeTime value={createdAt} />;
		},
	},
	{
		id: "actions",
		cell: ({ row }) => <RepositoryRowActions repository={row.original} />,
	},
];

function RepositoryRowActions({ repository }: { repository: Repository }) {
	const actions = useRepositoryActions(repository);
	return <RepositoryActions repository={repository} actions={actions} />;
}

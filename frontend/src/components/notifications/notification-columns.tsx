import type { ColumnDef } from "@tanstack/react-table";
import { RelativeTime } from "@/components/relative-time";
import {
	NotificationIdentity,
	NotificationActions,
	EnabledSwitch,
} from "@/components/notifications/notification-actions";
import { NotificationStatusBadge } from "@/components/notifications/notification-status-badge";
import type { Notification } from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import { dataTableFeatures } from "@/components/tables/table-features";
import { notificationTypeLabel } from "@/components/notifications/notification-type";

export const columns: ColumnDef<typeof dataTableFeatures, Notification>[] = [
	{
		accessorKey: "name",
		header: m.columnName(),
		cell: ({ row }) => <NotificationIdentity notification={row.original} />,
	},
	{
		id: "status",
		accessorFn: (row) => row.status,
		header: m.columnStatus(),
		cell: ({ row }) => <NotificationStatusBadge status={row.original.status} />,
	},
	{
		id: "type",
		accessorFn: (row) => row.type,
		header: m.columnType(),
		cell: ({ row }) => notificationTypeLabel(row.original.type),
	},
	{
		id: "enabled",
		accessorFn: (row) => String(row.enabled),
		header: m.enabled(),
		cell: ({ row }) => <EnabledSwitch notification={row.original} />,
	},
	{
		id: "apps",
		accessorFn: (row) => row.applicationIds.length,
		header: m.columnApps(),
		cell: ({ row }) =>
			row.original.allApplications ? m.allApplications() : row.original.applicationIds.length,
	},
	{
		id: "updatedAt",
		accessorFn: (row) => row.updatedAt,
		header: m.columnUpdatedAt(),
		cell: ({ row }) => (
			<RelativeTime value={row.original.updatedAt} fallback={row.original.updatedAt} />
		),
	},
	{
		id: "createdAt",
		accessorFn: (row) => row.createdAt,
		header: m.columnCreatedAt(),
		cell: ({ row }) => (
			<RelativeTime value={row.original.createdAt} fallback={row.original.createdAt} />
		),
	},
	{
		id: "actions",
		cell: ({ row }) => <NotificationActions notification={row.original} />,
	},
];

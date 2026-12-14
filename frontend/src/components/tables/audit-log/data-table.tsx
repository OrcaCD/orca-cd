import { Fragment } from "react";
import { type ColumnDef, type Row, useTable } from "@tanstack/react-table";
import { Badge } from "@/components/ui/badge";
import {
	Table,
	TableBody,
	TableCell,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table";
import { LocaleDateTime } from "@/components/relative-time";
import { useNow } from "@/hooks/use-now";
import { auditTargetTypeLabel, type AuditLog } from "@/lib/audit-log";
import { m } from "@/lib/paraglide/messages";
import { cn, formatDay, startOfDay } from "@/lib/utils";
import { auditLogTableFeatures } from "./table-features";

interface AuditLogsDataTableProps {
	columns: ColumnDef<typeof auditLogTableFeatures, AuditLog>[];
	data: AuditLog[];
	emptyMessage?: string;
}

function AuditLogDetailItem({
	label,
	children,
	mono = false,
}: {
	label: string;
	children: React.ReactNode;
	mono?: boolean;
}) {
	return (
		<div className="flex flex-col gap-0.5 min-w-0">
			<dt className="text-muted-foreground">{label}</dt>
			<dd className={cn("text-foreground break-all", mono && "font-mono select-all")}>
				{children}
			</dd>
		</div>
	);
}

function AuditLogExpandedDetails({ log }: { log: AuditLog }) {
	const createdAt = log.createdAt ? new Date(log.createdAt) : null;
	const validDate = createdAt && !Number.isNaN(createdAt.getTime()) ? createdAt : null;

	return (
		<dl className="grid grid-cols-1 gap-x-6 gap-y-3 text-xs sm:grid-cols-2 lg:grid-cols-3">
			{validDate && (
				<AuditLogDetailItem label={m.auditLogDetailTimestamp()}>
					<LocaleDateTime date={validDate} />
				</AuditLogDetailItem>
			)}
			<AuditLogDetailItem label={m.auditLogDetailEventType()} mono>
				{log.eventType}
			</AuditLogDetailItem>
			<AuditLogDetailItem label={m.auditLogDetailEventId()} mono>
				{log.id}
			</AuditLogDetailItem>
			<AuditLogDetailItem label={m.auditLogDetailResourceType()}>
				<span className="inline-flex items-center gap-1.5">
					<span>{auditTargetTypeLabel(log.targetType)}</span>
					{log.targetDeleted && (
						<Badge variant="outline" className="h-4.5 px-1.5 text-[10px]">
							{m.auditLogDetailResourceDeleted()}
						</Badge>
					)}
				</span>
			</AuditLogDetailItem>
			{log.targetId && (
				<AuditLogDetailItem label={m.auditLogDetailResourceId()} mono>
					{log.targetId}
				</AuditLogDetailItem>
			)}
			{log.user && (
				<>
					<AuditLogDetailItem label={m.auditLogDetailUser()}>{log.user.email}</AuditLogDetailItem>
					<AuditLogDetailItem label={m.auditLogDetailUserId()} mono>
						{log.user.id}
					</AuditLogDetailItem>
				</>
			)}
			{log.apiTokenId && (
				<>
					{log.apiTokenName && (
						<AuditLogDetailItem label={m.auditLogDetailApiToken()}>
							{log.apiTokenName}
						</AuditLogDetailItem>
					)}
					<AuditLogDetailItem label={m.auditLogDetailApiTokenId()} mono>
						{log.apiTokenId}
					</AuditLogDetailItem>
				</>
			)}
		</dl>
	);
}

function groupRowsByDay(
	rows: Row<typeof auditLogTableFeatures, AuditLog>[],
	now: Date,
): {
	row: Row<typeof auditLogTableFeatures, AuditLog>;
	dayHeading: string | null;
	dayKey: number | null;
}[] {
	const result: {
		row: Row<typeof auditLogTableFeatures, AuditLog>;
		dayHeading: string | null;
		dayKey: number | null;
	}[] = [];
	let lastDayKey: number | null = null;

	for (const row of rows) {
		const date = new Date(row.original.createdAt);
		let dayHeading: string | null = null;
		let dayKey: number | null = null;
		if (!Number.isNaN(date.getTime())) {
			dayKey = startOfDay(date);
			if (dayKey !== lastDayKey) {
				dayHeading = formatDay(date, now);
				lastDayKey = dayKey;
			}
		}
		result.push({ row, dayHeading, dayKey });
	}

	return result;
}

export function AuditLogsDataTable({
	columns,
	data,
	emptyMessage = m.noData(),
}: AuditLogsDataTableProps) {
	const now = useNow();
	const table = useTable({
		features: auditLogTableFeatures,
		data,
		columns,
		getRowId: (row) => row.id,
		getRowCanExpand: () => true,
	});

	const rowEntries = groupRowsByDay(table.getRowModel().rows, new Date(now));

	return (
		<div className="overflow-hidden rounded-xl border bg-card">
			<Table>
				<TableHeader>
					{table.getHeaderGroups().map((headerGroup) => (
						<TableRow key={headerGroup.id} className="hover:bg-transparent">
							{headerGroup.headers.map((header) => (
								<TableHead
									key={header.id}
									className={cn(
										"px-4 text-muted-foreground",
										header.id === "expand" && "w-10 px-2",
									)}
								>
									{header.isPlaceholder ? null : <table.FlexRender header={header} />}
								</TableHead>
							))}
						</TableRow>
					))}
				</TableHeader>
				<TableBody>
					{rowEntries.length ? (
						rowEntries.map(({ row, dayHeading, dayKey }) => {
							const cells = row.getAllCells();
							const colCount = cells.length;
							const expanded = row.getIsExpanded();
							return (
								<Fragment key={row.id}>
									{dayHeading !== null && (
										<TableRow
											key={`day-${dayKey}`}
											className="bg-muted/30 hover:bg-muted/30"
											data-day-group=""
										>
											<TableCell
												colSpan={colCount}
												className="px-4 py-2 text-xs font-medium text-muted-foreground"
											>
												{dayHeading}
											</TableCell>
										</TableRow>
									)}
									<TableRow
										className="cursor-pointer"
										data-state={expanded ? "expanded" : undefined}
										onClick={() => {
											if (window.getSelection()?.toString()) {
												return;
											}
											row.toggleExpanded();
										}}
									>
										{cells.map((cell) => (
											<TableCell
												key={cell.id}
												className={cn("px-4 py-3", cell.column.id === "expand" && "w-10 px-2")}
											>
												<table.FlexRender cell={cell} />
											</TableCell>
										))}
									</TableRow>
									{expanded && (
										<TableRow className="bg-muted/20 hover:bg-muted/20">
											<TableCell colSpan={colCount} className="px-4 py-3.5 whitespace-normal">
												<AuditLogExpandedDetails log={row.original} />
											</TableCell>
										</TableRow>
									)}
								</Fragment>
							);
						})
					) : (
						<TableRow className="hover:bg-transparent">
							<TableCell
								colSpan={columns.length}
								className="h-24 text-center text-muted-foreground"
							>
								{emptyMessage}
							</TableCell>
						</TableRow>
					)}
				</TableBody>
			</Table>
		</div>
	);
}

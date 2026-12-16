import { useState } from "react";
import {
	type ColumnDef,
	type ColumnVisibilityState,
	type SortingState,
	useTable,
} from "@tanstack/react-table";
import {
	Table,
	TableBody,
	TableCell,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table";
import { m } from "@/lib/paraglide/messages";
import { DataTableColumnHeader } from "./data-table-column-header";
import { DataTableViewOptions } from "./data-table-view-options";
import { dataTableFeatures } from "./table-features";

interface ResourceTableProps<T extends { id: string }> {
	columns: ColumnDef<typeof dataTableFeatures, T>[];
	data: T[];
	initialVisibility: ColumnVisibilityState;
	total: string;
}

export function ResourceTable<T extends { id: string }>({
	columns,
	data,
	initialVisibility,
	total,
}: ResourceTableProps<T>) {
	const [sorting, setSorting] = useState<SortingState>([]);
	const [columnVisibility, setColumnVisibility] = useState(initialVisibility);
	const table = useTable({
		features: dataTableFeatures,
		data,
		columns,
		onSortingChange: setSorting,
		onColumnVisibilityChange: setColumnVisibility,
		state: { sorting, columnVisibility },
	});

	return (
		<div className="min-w-0 overflow-hidden rounded-xl border bg-card shadow-xs">
			<Table>
				<TableHeader>
					{table.getHeaderGroups().map((headerGroup) => (
						<TableRow key={headerGroup.id}>
							{headerGroup.headers.map((header) => (
								<TableHead
									key={header.id}
									className="h-11 bg-[color-mix(in_oklab,var(--muted)_40%,var(--card))] px-3 last:sticky last:right-0 last:w-14"
								>
									{header.column.id === "actions" ? (
										<span className="sr-only">{m.actions()}</span>
									) : typeof header.column.columnDef.header === "string" ? (
										<DataTableColumnHeader
											column={header.column}
											title={header.column.columnDef.header}
										/>
									) : (
										<table.FlexRender header={header} />
									)}
								</TableHead>
							))}
						</TableRow>
					))}
				</TableHeader>
				<TableBody>
					{table.getRowModel().rows.map((row) => (
						<TableRow key={row.original.id} className="group/row hover:bg-muted">
							{row.getVisibleCells().map((cell) => (
								<TableCell
									key={cell.column.id}
									className="px-4 py-2.5 last:sticky last:right-0 last:bg-card last:px-3 last:text-right last:group-hover/row:bg-muted last:group-has-aria-expanded/row:bg-muted"
								>
									<table.FlexRender cell={cell} />
								</TableCell>
							))}
						</TableRow>
					))}
				</TableBody>
			</Table>
			<div className="flex flex-wrap items-center justify-between gap-2 border-t bg-muted/35 px-4 py-2 text-xs text-muted-foreground">
				{total}
				<DataTableViewOptions table={table} className="flex" />
			</div>
		</div>
	);
}

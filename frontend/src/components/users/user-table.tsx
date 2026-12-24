import { SearchField } from "@/components/search-field";
import { type ColumnVisibilityState, type SortingState, useTable } from "@tanstack/react-table";

import {
	Table,
	TableBody,
	TableCell,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table";
import { useMemo, useState } from "react";
import { DataTableViewOptions } from "@/components/tables/data-table-view-options";
import { toSearchableText } from "@/lib/utils";
import { m } from "@/lib/paraglide/messages";
import UpsertUserDialog from "@/components/users/upsert-user-dialog";
import { dataTableFeatures } from "@/components/tables/table-features";
import { columns } from "@/components/users/user-columns";
import type { UserDetail } from "@/lib/users";
import { roleName } from "@/lib/roles";

function searchText({ name, email, roles, providers }: UserDetail): string {
	return toSearchableText([name, email, ...roles.map(roleName), ...providers]);
}

export function UserTable({ users }: { users: UserDetail[] }) {
	const [sorting, setSorting] = useState<SortingState>([]);
	const [search, setSearch] = useState("");
	const [columnVisibility, setColumnVisibility] = useState<ColumnVisibilityState>({});

	const query = search.trim().toLowerCase();
	const found = useMemo(
		() => (query ? users.filter((user) => searchText(user).includes(query)) : users),
		[users, query],
	);

	const table = useTable({
		features: dataTableFeatures,
		data: found,
		columns,
		// Users added or removed elsewhere move the rows, whose open dialogs have to stay with their user.
		getRowId: (user) => user.id,
		onSortingChange: setSorting,
		onColumnVisibilityChange: setColumnVisibility,
		state: {
			sorting,
			columnVisibility,
		},
	});

	return (
		<div>
			<div className="flex items-center pb-6">
				<SearchField
					value={search}
					onChange={setSearch}
					label={m.searchUsersLabel()}
					placeholder={m.searchUsers()}
					className="w-md max-w-full min-w-0"
				/>

				<DataTableViewOptions table={table} />

				<div className="mx-2"></div>

				<UpsertUserDialog user={null} />
			</div>
			<div className="overflow-hidden rounded-xl border bg-card">
				<Table>
					<TableHeader>
						{table.getHeaderGroups().map((headerGroup) => (
							<TableRow key={headerGroup.id}>
								{headerGroup.headers.map((header) => {
									return (
										<TableHead key={header.id}>
											{header.isPlaceholder ? null : <table.FlexRender header={header} />}
										</TableHead>
									);
								})}
							</TableRow>
						))}
					</TableHeader>
					<TableBody>
						{table.getRowModel().rows?.length ? (
							table.getRowModel().rows.map((row) => (
								<TableRow key={row.id}>
									{row.getVisibleCells().map((cell) => (
										<TableCell key={cell.id} className="px-4">
											<table.FlexRender cell={cell} />
										</TableCell>
									))}
								</TableRow>
							))
						) : (
							<TableRow>
								<TableCell colSpan={columns.length} className="h-24 text-center">
									{m.noResults()}
								</TableCell>
							</TableRow>
						)}
					</TableBody>
				</Table>
			</div>
		</div>
	);
}

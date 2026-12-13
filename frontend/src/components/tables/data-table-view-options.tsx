"use client";

import { type RowData, type Table } from "@tanstack/react-table";
import { Settings2 } from "lucide-react";

import { Button } from "@/components/ui/button";
import {
	DropdownMenu,
	DropdownMenuCheckboxItem,
	DropdownMenuContent,
	DropdownMenuGroup,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";
import { m } from "@/lib/paraglide/messages";
import { dataTableFeatures } from "./table-features";

export function DataTableViewOptions<TData extends RowData>({
	table,
	className = "hidden lg:flex",
}: {
	className?: string;
	table: Table<typeof dataTableFeatures, TData>;
}) {
	return (
		<DropdownMenu>
			<DropdownMenuTrigger
				render={
					<Button variant="outline" size="sm" className={cn("ml-auto h-8", className)}>
						<Settings2 />
						{m.columnOptions()}
					</Button>
				}
			></DropdownMenuTrigger>
			<DropdownMenuContent align="end">
				<DropdownMenuGroup>
					<DropdownMenuLabel>{m.toggleColumns()}</DropdownMenuLabel>
					<DropdownMenuSeparator />
					{table
						.getAllColumns()
						.filter((column) => typeof column.accessorFn !== "undefined" && column.getCanHide())
						.map((column) => {
							return (
								<DropdownMenuCheckboxItem
									key={column.id}
									className={typeof column.columnDef.header === "string" ? undefined : "capitalize"}
									checked={column.getIsVisible()}
									onCheckedChange={(value) => column.toggleVisibility(!!value)}
								>
									{typeof column.columnDef.header === "string"
										? column.columnDef.header
										: column.id}
								</DropdownMenuCheckboxItem>
							);
						})}
				</DropdownMenuGroup>
			</DropdownMenuContent>
		</DropdownMenu>
	);
}

import type { ComponentProps, ReactNode } from "react";
import { LayoutToggleGroup } from "./resources/layout-toggle-group";
import { SearchField } from "./search-field";

type ToolbarProps = ComponentProps<typeof SearchField> &
	ComponentProps<typeof LayoutToggleGroup> & { children?: ReactNode };

export function ResourceToolbar({ viewMode, setViewMode, children, ...search }: ToolbarProps) {
	return (
		<div className="flex flex-wrap items-center gap-2 sm:gap-3">
			<SearchField {...search} className="min-w-0 flex-1" />
			{children && (
				<div className="order-last flex w-full gap-2 md:order-none md:w-auto">{children}</div>
			)}
			<LayoutToggleGroup viewMode={viewMode} setViewMode={setViewMode} />
		</div>
	);
}

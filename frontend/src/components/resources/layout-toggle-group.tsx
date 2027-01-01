import { m } from "@/lib/paraglide/messages";
import { LayoutGrid, List } from "lucide-react";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { toPreferredLayout, type PreferredLayout } from "@/lib/layout-preference";

export function LayoutToggleGroup({
	viewMode,
	setViewMode,
}: {
	viewMode: string;
	setViewMode: (layout: PreferredLayout) => void;
}) {
	return (
		<ToggleGroup
			className="shrink-0 bg-card"
			variant="outline"
			spacing={0}
			value={[viewMode]}
			onValueChange={(value) => {
				const nextLayout = toPreferredLayout(value[0]);
				if (nextLayout) {
					setViewMode(nextLayout);
				}
			}}
		>
			<ToggleGroupItem
				value="grid"
				aria-label={m.gridView()}
				title={m.gridView()}
				className="text-muted-foreground aria-pressed:bg-primary/10 aria-pressed:text-primary"
			>
				<LayoutGrid className="h-4 w-4" />
			</ToggleGroupItem>

			<ToggleGroupItem
				value="table"
				aria-label={m.tableView()}
				title={m.tableView()}
				className="text-muted-foreground aria-pressed:bg-primary/10 aria-pressed:text-primary"
			>
				<List className="h-4 w-4" />
			</ToggleGroupItem>
		</ToggleGroup>
	);
}

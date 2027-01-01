import { m } from "@/lib/paraglide/messages";
import { LayoutGrid, List } from "lucide-react";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";

export const resourceLayouts = ["grid", "table"] as const;
export type ResourceLayout = (typeof resourceLayouts)[number];

export function LayoutToggleGroup({
	layout,
	setLayout,
}: {
	layout: ResourceLayout;
	setLayout: (layout: ResourceLayout) => void;
}) {
	return (
		<ToggleGroup
			className="shrink-0 bg-card"
			variant="outline"
			spacing={0}
			value={[layout]}
			onValueChange={([value]) => {
				const next = resourceLayouts.find((choice) => choice === value);
				if (next) {
					setLayout(next);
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

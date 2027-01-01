import { ListTree, Table2 } from "lucide-react";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { m } from "@/lib/paraglide/messages";

export const historyLayouts = ["timeline", "table"] as const;
type HistoryLayout = (typeof historyLayouts)[number];

export function HistoryLayoutToggle({
	layout,
	setLayout,
}: {
	layout: HistoryLayout;
	setLayout: (layout: HistoryLayout) => void;
}) {
	return (
		<ToggleGroup
			variant="outline"
			spacing={0}
			value={[layout]}
			onValueChange={([value]) => {
				const next = historyLayouts.find((choice) => choice === value);
				if (next) {
					setLayout(next);
				}
			}}
		>
			<ToggleGroupItem value="timeline" aria-label={m.applicationHistoryViewTimeline()}>
				<ListTree className="h-4 w-4" />
			</ToggleGroupItem>

			<ToggleGroupItem value="table" aria-label={m.applicationHistoryViewTable()}>
				<Table2 className="h-4 w-4" />
			</ToggleGroupItem>
		</ToggleGroup>
	);
}

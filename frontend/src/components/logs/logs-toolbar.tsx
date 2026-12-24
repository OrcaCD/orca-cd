import { useState, type ReactNode } from "react";
import { SearchField } from "@/components/search-field";
import { Switch } from "@/components/ui/switch";
import { m } from "@/lib/paraglide/messages";

/** Filter and follow state that a `LogsToolbar` and its `LogsPanel` share. */
export function useLogsControls() {
	const [filter, setFilter] = useState("");
	const [follow, setFollow] = useState(true);
	return { filter, setFilter, follow, setFollow };
}

export type LogsControls = ReturnType<typeof useLogsControls>;

export function LogsToolbar({
	controls: { filter, setFilter, follow, setFollow },
	children,
}: {
	controls: LogsControls;
	children?: ReactNode;
}) {
	return (
		<div className="flex flex-wrap items-center gap-3">
			<SearchField
				value={filter}
				onChange={setFilter}
				label={m.monitoringLogsFilter()}
				placeholder={m.monitoringLogsFilter()}
				className="w-56"
			/>
			<label className="flex items-center gap-2 text-sm">
				<Switch
					checked={follow}
					onCheckedChange={setFollow}
					aria-label={m.monitoringLogsFollow()}
				/>
				{m.monitoringLogsFollow()}
			</label>
			{children}
		</div>
	);
}

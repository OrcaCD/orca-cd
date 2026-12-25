import { SearchField } from "@/components/search-field";
import { createFileRoute } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import ErrorAlert from "@/components/alerts/error-alert";
import {
	HistoryLayoutToggle,
	historyLayouts,
} from "@/components/applications/history/history-layout-toggle";
import { HistoryTimeline } from "@/components/applications/history/history-timeline";
import { RolledBackBanner } from "@/components/applications/rolled-back-banner";
import { getColumns } from "@/components/applications/history/event-columns";
import { ApplicationEventsDataTable } from "@/components/applications/history/event-table";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { useStoredChoice } from "@/hooks/use-stored-choice";
import { useApplicationEvents } from "@/lib/application-events";
import { SyncStatus, useApplication } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/applications/$id/history")({
	component: ApplicationHistoryPage,
	head: () => ({
		meta: [
			{
				title: `${m.pageApplications()} - ${m.applicationHistory()}`,
			},
		],
	}),
});

function ApplicationHistoryPage() {
	const { id } = Route.useParams();
	const [search, setSearch] = useState("");
	const debouncedSearch = useDebouncedValue(search.trim());
	const [layout, setLayout] = useStoredChoice("orca-history-layout", historyLayouts, "timeline");
	const { data: application } = useApplication(id);
	const deploying = application?.syncStatus === SyncStatus.Syncing;
	const columns = useMemo(
		() => getColumns(id, application?.currentDeploymentId, deploying),
		[id, application?.currentDeploymentId, deploying],
	);
	const {
		items: events,
		error,
		hasMore,
		loadingMore,
		loadMore,
	} = useApplicationEvents(id, debouncedSearch);
	const emptyMessage = debouncedSearch ? m.noResults() : m.applicationHistoryEmpty();

	return (
		<div className="flex flex-col gap-6">
			<h1 className="text-2xl leading-8 font-semibold tracking-tight">{m.applicationHistory()}</h1>
			{application ? <RolledBackBanner application={application} /> : null}
			<div className="flex items-center justify-between gap-4">
				<SearchField
					value={search}
					onChange={setSearch}
					label={m.searchApplicationHistoryLabel()}
					placeholder={m.searchApplicationHistory()}
					className="w-md max-w-full"
				/>
				<HistoryLayoutToggle layout={layout} setLayout={setLayout} />
			</div>

			{error && !events ? (
				<ErrorAlert title={m.applicationHistoryLoadFailed()} error={error} />
			) : !events ? (
				<div className="flex flex-col gap-2">
					<Skeleton className="h-10 w-full" />
					<Skeleton className="h-10 w-full" />
					<Skeleton className="h-10 w-full" />
				</div>
			) : (
				<>
					{layout === "table" ? (
						<ApplicationEventsDataTable
							columns={columns}
							data={events}
							emptyMessage={emptyMessage}
						/>
					) : events.length > 0 ? (
						<HistoryTimeline
							events={events}
							applicationId={id}
							currentDeploymentId={application?.currentDeploymentId}
							deploying={deploying}
						/>
					) : (
						<div className="rounded-lg border border-dashed p-10 text-center text-sm text-muted-foreground">
							{emptyMessage}
						</div>
					)}

					{hasMore ? (
						<Button variant="outline" disabled={loadingMore} onClick={loadMore}>
							{loadingMore ? m.applicationHistoryLoadingMore() : m.loadMore()}
						</Button>
					) : (
						events.length > 0 && (
							<p className="text-sm text-muted-foreground text-center">
								{m.applicationHistoryEnd()}
							</p>
						)
					)}
				</>
			)}
		</div>
	);
}

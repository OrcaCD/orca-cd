import { createFileRoute } from "@tanstack/react-router";
import { useState } from "react";
import { ResourceTableSkeleton } from "@/components/resources/collection-states";
import { SearchField } from "@/components/search-field";
import { AuditLogsDataTable } from "@/components/audit-log/audit-log-table";
import { Button } from "@/components/ui/button";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { useAuditLogs } from "@/lib/audit-log";
import { m } from "@/lib/paraglide/messages";
import ErrorAlert from "@/components/alerts/error-alert";

export const Route = createFileRoute("/_authenticated/admin/audit-log")({
	component: AuditLogPage,
	head: () => ({
		meta: [
			{
				title: `${m.admin()} - ${m.adminAuditLog()}`,
			},
		],
	}),
});

function AuditLogPage() {
	const [search, setSearch] = useState("");
	const debouncedSearch = useDebouncedValue(search.trim());
	const { items: logs, error, hasMore, loadingMore, loadMore } = useAuditLogs(debouncedSearch);

	return (
		<div className="flex flex-col gap-6">
			<SearchField
				value={search}
				onChange={setSearch}
				label={m.searchAuditLogLabel()}
				placeholder={m.searchAuditLog()}
				className="w-md max-w-full"
			/>

			{error && !logs ? (
				<ErrorAlert title={m.somethingWentWrong()} error={error} />
			) : !logs ? (
				<ResourceTableSkeleton label={m.auditLogLoading()} />
			) : (
				<>
					<AuditLogsDataTable
						data={logs}
						emptyMessage={debouncedSearch ? m.noResults() : m.noData()}
					/>

					{hasMore ? (
						<Button variant="outline" disabled={loadingMore} onClick={loadMore}>
							{loadingMore ? m.auditLogLoadingMore() : m.loadMore()}
						</Button>
					) : (
						logs.length > 0 && (
							<p className="text-sm text-muted-foreground text-center">{m.noMoreLogs()}</p>
						)
					)}
				</>
			)}
		</div>
	);
}

import { createFileRoute } from "@tanstack/react-router";
import { useMemo, useState } from "react";
import useSWRInfinite from "swr/infinite";
import { ResourceTableSkeleton } from "@/components/resources/collection-states";
import { SearchField } from "@/components/search-field";
import { columns } from "@/components/audit-log/audit-log-columns";
import { AuditLogsDataTable } from "@/components/audit-log/audit-log-table";
import { Button } from "@/components/ui/button";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { fetcher } from "@/lib/api";
import type { AuditLogsPage } from "@/lib/audit-log";
import { m } from "@/lib/paraglide/messages";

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

const AUDIT_LOG_LIMIT = 20;

const getKey = (search: string) => (pageIndex: number, previousPageData: AuditLogsPage | null) => {
	if (previousPageData && !previousPageData.hasMore) {
		return null;
	}
	const offset = pageIndex * AUDIT_LOG_LIMIT;
	const searchParam = search ? `&search=${encodeURIComponent(search)}` : "";
	return `/admin/audit-logs?limit=${AUDIT_LOG_LIMIT}&offset=${offset}${searchParam}`;
};

function AuditLogPage() {
	const [search, setSearch] = useState("");
	const debouncedSearch = useDebouncedValue(search.trim());
	const { data, size, setSize, isLoading, isValidating } = useSWRInfinite<AuditLogsPage>(
		getKey(debouncedSearch),
		fetcher,
		{
			keepPreviousData: true,
		},
	);

	const logs = useMemo(() => (data ? data.flatMap((page) => page.items) : []), [data]);
	const lastPage = data?.[data.length - 1];
	const hasMore = Boolean(lastPage?.hasMore);
	const loadingMore = isValidating && Boolean(data) && size > (data?.length ?? 0);

	return (
		<div className="flex flex-col gap-6">
			<SearchField
				value={search}
				onChange={setSearch}
				label={m.searchAuditLogLabel()}
				placeholder={m.searchAuditLog()}
				className="w-md max-w-full"
			/>

			{isLoading && !data ? (
				<ResourceTableSkeleton label={m.auditLogLoading()} />
			) : (
				<>
					<AuditLogsDataTable
						columns={columns}
						data={logs}
						emptyMessage={debouncedSearch ? m.noResults() : m.noData()}
					/>

					{hasMore ? (
						<Button variant="outline" disabled={loadingMore} onClick={() => setSize(size + 1)}>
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

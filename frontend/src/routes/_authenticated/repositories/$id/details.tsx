import { createFileRoute } from "@tanstack/react-router";
import { AppWindow, Clock, KeyRound, RefreshCw } from "lucide-react";
import ErrorAlert from "@/components/alerts/error-alert";
import { RepositoryStatusBadge } from "@/components/repositories/repository-status-badge";
import { getSyncTypeIcon } from "@/components/repositories/repository-sync-type";
import { EmptyState } from "@/components/empty-state";
import { RelativeTime } from "@/components/relative-time";
import {
	getTriggerLabel,
	RepositoryUrl,
	useRepositoryActions,
} from "@/components/repositories/repository-actions";
import { SummaryCard } from "@/components/summary-card";
import { columns } from "@/components/applications/application-columns";
import { ResourceTable } from "@/components/tables/resource-table";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import { useFetch } from "@/lib/api";
import type { ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import {
	getGitProviderIconClass,
	getGitProviderIconPath,
	type Repository,
} from "@/lib/repositories";
import { cn } from "@/lib/utils";

export const Route = createFileRoute("/_authenticated/repositories/$id/details")({
	component: RepositoryDetailsPage,
	head: () => ({
		meta: [{ title: `${m.pageRepositories()} - ${m.details()}` }],
	}),
});

function RepositoryApplications({ repositoryId }: { repositoryId: string }) {
	const { data } = useFetch<ApplicationListItem[]>("/applications");
	const apps = data?.filter((app) => app.repositoryId === repositoryId);

	return (
		<section className="flex flex-col gap-3">
			<h2 className="flex items-center gap-2 text-base font-semibold">
				<AppWindow className="size-5" />
				{m.navApplications()}
			</h2>
			{!apps ? (
				<Skeleton className="h-32 w-full" />
			) : apps.length === 0 ? (
				<EmptyState
					icon={AppWindow}
					title={m.cardRepositoryUnused()}
					description={m.repositoryNoApplicationsDescription()}
				/>
			) : (
				<ResourceTable
					columns={columns}
					data={apps}
					initialVisibility={{ repository: false, path: false, commit: false }}
					total={m.cardScopeApplications({ count: apps.length })}
				/>
			)}
		</section>
	);
}

function RepositoryHeader({ repository }: { repository: Repository }) {
	const { canSync, pending, sync } = useRepositoryActions(repository);

	return (
		<div className="flex flex-wrap items-start justify-between gap-3">
			<div className="flex min-w-0 items-center gap-3">
				<div className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-muted ring-1 ring-foreground/5 ring-inset">
					<img
						src={getGitProviderIconPath(repository.provider)}
						alt={m.gitProviderAlt()}
						className={cn("size-5", getGitProviderIconClass(repository.provider))}
					/>
				</div>
				<div className="min-w-0">
					<div className="flex flex-wrap items-center gap-3">
						<h1 className="text-2xl leading-8 font-semibold tracking-tight wrap-anywhere">
							{repository.name}
						</h1>
						<RepositoryStatusBadge status={repository.syncStatus} />
					</div>
					<div className="text-sm text-muted-foreground">
						<RepositoryUrl url={repository.url} />
					</div>
				</div>
			</div>
			{canSync && (
				<Button variant="outline" onClick={sync} disabled={pending}>
					<RefreshCw className={cn(pending && "animate-spin")} />
					{m.sync()}
				</Button>
			)}
		</div>
	);
}

function RepositoryDetailsPage() {
	const { id } = Route.useParams();
	// Errors are shown by the layout
	const { data: repository } = useFetch<Repository>(`/repositories/${id}`);

	if (!repository) {
		return (
			<div className="flex flex-col gap-6">
				<Skeleton className="h-10 w-64" />
				<div className="grid gap-4 sm:grid-cols-3">
					<Skeleton className="h-24" />
					<Skeleton className="h-24" />
					<Skeleton className="h-24" />
				</div>
				<Skeleton className="h-64 w-full" />
			</div>
		);
	}

	return (
		<div className="flex flex-col gap-6">
			<RepositoryHeader repository={repository} />

			{repository.syncStatus === "failed" && repository.lastSyncError && (
				<ErrorAlert title={m.repositoryLastSyncFailed()} description={repository.lastSyncError} />
			)}

			<div className="grid gap-4 sm:grid-cols-3">
				<SummaryCard icon={<Clock className="size-4" />} label={m.columnLastSync()}>
					<span className="text-sm font-medium">
						<RelativeTime value={repository.lastSyncedAt} fallback={m.never()} />
					</span>
				</SummaryCard>

				<SummaryCard
					icon={getSyncTypeIcon(repository.syncType, "size-4")}
					label={m.columnSyncType()}
				>
					<span className="text-sm font-medium">{getTriggerLabel(repository)}</span>
				</SummaryCard>

				<SummaryCard icon={<KeyRound className="size-4" />} label={m.columnAuthMethod()}>
					<span className="text-sm font-medium capitalize">{repository.authMethod}</span>
				</SummaryCard>
			</div>

			<RepositoryApplications repositoryId={repository.id} />
		</div>
	);
}

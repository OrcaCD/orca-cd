import { RelativeTime } from "@/components/relative-time";
import { Link } from "@tanstack/react-router";
import { CircleCheck, GitBranch, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import {
	Item,
	ItemActions,
	ItemContent,
	ItemDescription,
	ItemGroup,
	ItemTitle,
} from "@/components/ui/item";
import { Skeleton } from "@/components/ui/skeleton";
import { m } from "@/lib/paraglide/messages";
import {
	repositorySyncIndicators,
	type Repository,
	type RepositorySyncStatus,
	useRepositories,
} from "@/lib/repositories";
import { cn } from "@/lib/utils";
import { Metric, MetricCardHeader } from "@/components/metric-card";
import { useRepositoryActions } from "@/components/repositories/repository-actions";
import { statusDotClass } from "@/lib/status-tone";

const maxListedRepositories = 4;

// Failed repositories first, as they are the ones that need an action.
const syncStatusOrder: RepositorySyncStatus[] = ["failed", "syncing", "unknown", "success"];

export function RepositoriesCard() {
	const { data: repositories } = useRepositories();

	const synced = repositories?.filter((repo) => repo.syncStatus === "success").length ?? 0;
	const total = repositories?.length ?? 0;
	const failed = repositories?.filter((repo) => repo.syncStatus === "failed").length ?? 0;
	const listed = [...(repositories ?? [])]
		.sort(
			(a, b) =>
				syncStatusOrder.indexOf(a.syncStatus) - syncStatusOrder.indexOf(b.syncStatus) ||
				a.name.localeCompare(b.name),
		)
		.slice(0, maxListedRepositories);

	return (
		<Card>
			<MetricCardHeader
				icon={GitBranch}
				title={m.navRepositories()}
				description={m.overviewRepositoriesDescription()}
			/>
			<CardContent className="flex flex-col gap-3">
				{repositories ? (
					<>
						<Metric
							value={synced}
							label={m.overviewRepositoriesSynced({ total })}
							tone={failed > 0 ? "error" : "default"}
						/>
						{total > 0 && synced === total ? (
							<p className="flex items-center gap-1.5 text-xs text-emerald-700 dark:text-emerald-400">
								<CircleCheck className="size-3.5" />
								{m.overviewRepositoriesAllSynced()}
							</p>
						) : null}
						{listed.length > 0 ? (
							<ItemGroup className="gap-0">
								{listed.map((repo) => (
									<RepositoryRow key={repo.id} repo={repo} />
								))}
							</ItemGroup>
						) : null}
						{total > maxListedRepositories ? (
							<Link
								to="/repositories"
								className="block px-2.5 text-xs text-muted-foreground hover:text-foreground"
							>
								{m.applicationsAttentionMore({ count: total - maxListedRepositories })}
							</Link>
						) : null}
					</>
				) : (
					<>
						<Skeleton className="h-8 w-20" />
						<Skeleton className="h-16 w-full" />
					</>
				)}
			</CardContent>
		</Card>
	);
}

function RepositoryRow({ repo }: { repo: Repository }) {
	const { canSync, pending, sync } = useRepositoryActions(repo);

	const detail =
		repo.syncStatus === "failed" && repo.lastSyncError ? (
			repo.lastSyncError
		) : repo.lastSyncedAt ? (
			<RelativeTime
				value={repo.lastSyncedAt}
				format={(time) => m.overviewRepositoriesLastSynced({ time })}
			/>
		) : (
			m.never()
		);

	return (
		<Item size="xs" className="hover:bg-muted/40">
			<span
				className={cn(
					"size-1.5 shrink-0 rounded-full",
					statusDotClass[repositorySyncIndicators[repo.syncStatus].tone],
				)}
			/>
			<ItemContent className="min-w-0">
				<ItemTitle className="w-full">
					<Link
						to="/repositories/$id"
						params={{ id: repo.id }}
						className="truncate hover:underline"
					>
						{repo.name}
					</Link>
				</ItemTitle>
				<ItemDescription
					className={cn(
						"truncate text-xs",
						repo.syncStatus === "failed" && "text-red-600 dark:text-red-400",
					)}
					title={typeof detail === "string" ? detail : undefined}
				>
					{detail}
				</ItemDescription>
			</ItemContent>
			{canSync && repo.syncStatus !== "syncing" ? (
				<ItemActions>
					<Button
						variant="ghost"
						size="icon-sm"
						aria-label={m.syncRepository()}
						disabled={pending}
						onClick={sync}
					>
						<RefreshCw className={cn(pending && "animate-spin")} />
					</Button>
				</ItemActions>
			) : null}
		</Item>
	);
}

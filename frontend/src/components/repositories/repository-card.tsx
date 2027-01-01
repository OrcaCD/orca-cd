import { Link } from "@tanstack/react-router";
import { AppWindow, RefreshCw } from "lucide-react";
import { RelativeTime } from "@/components/relative-time";
import { RepositoryStatusBadge } from "@/components/repositories/repository-status-badge";
import { SyncTypeIcon } from "@/components/repositories/repository-sync-type";
import {
	getTriggerLabel,
	RepositoryActions,
	RepositoryIdentity,
	useRepositoryActions,
} from "@/components/repositories/repository-actions";
import { Button } from "@/components/ui/button";
import { Skeleton } from "@/components/ui/skeleton";
import type { ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import type { Repository } from "@/lib/repositories";
import { cn } from "@/lib/utils";
import { ResourceCard, CardError } from "@/components/resources/resource-card";

const maxListedApplications = 2;

function UsedBy({ apps }: { apps: ApplicationListItem[] | undefined }) {
	if (!apps) {
		return <Skeleton className="h-4 w-32" />;
	}
	if (apps.length === 0) {
		return <span className="truncate">{m.cardRepositoryUnused()}</span>;
	}

	return (
		<span className="flex min-w-0 items-center gap-1.5">
			<AppWindow className="size-3.5 shrink-0" />
			{apps.slice(0, maxListedApplications).map((app) => (
				<Link
					key={app.id}
					to="/applications/$id"
					params={{ id: app.id }}
					className="relative min-w-0 truncate rounded-md border bg-background px-1.5 py-0.5 text-foreground hover:border-primary/50"
				>
					{app.name}
				</Link>
			))}
			{apps.length > maxListedApplications ? (
				<span className="shrink-0">
					{m.applicationsAttentionMore({ count: apps.length - maxListedApplications })}
				</span>
			) : null}
		</span>
	);
}

export function RepositoryCard({
	repository,
	apps,
}: {
	repository: Repository;
	apps: ApplicationListItem[] | undefined;
}) {
	const actions = useRepositoryActions(repository);
	return (
		<ResourceCard
			identity={<RepositoryIdentity repository={repository} card />}
			actions={<RepositoryActions repository={repository} actions={actions} />}
			footer={<UsedBy apps={apps} />}
		>
			<div className="flex items-center justify-between gap-2">
				<RepositoryStatusBadge status={repository.syncStatus} />
				<RelativeTime
					value={repository.lastSyncedAt}
					className="relative text-xs text-muted-foreground"
				/>
			</div>
			{repository.syncStatus === "failed" && repository.lastSyncError && (
				<CardError message={repository.lastSyncError} className="mt-2" />
			)}
			<div className="mt-3 flex min-h-6 items-center gap-1.5 text-xs text-muted-foreground">
				<SyncTypeIcon syncType={repository.syncType} className="size-3.5 shrink-0" />
				<span className="truncate">{getTriggerLabel(repository)}</span>
				{actions.canSync && (
					<Button
						variant="outline"
						size="xs"
						className="relative ml-auto text-foreground"
						disabled={actions.pending}
						onClick={() => void actions.sync()}
					>
						<RefreshCw className={cn(actions.pending && "motion-safe:animate-spin")} />
						{m.sync()}
					</Button>
				)}
			</div>
		</ResourceCard>
	);
}

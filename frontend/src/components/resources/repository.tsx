import { useState } from "react";
import { Link } from "@tanstack/react-router";
import { ExternalLink, RefreshCw, Settings } from "lucide-react";
import { RepositoryStatusBadge } from "@/components/badges/repository-status-badge";
import { getSyncTypeLabel } from "@/components/badges/repository-sync-type-badge";
import { RelativeTime } from "@/components/relative-time";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { toast } from "@/components/ui/toast";
import { useFetch } from "@/lib/api";
import type { ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { useCanOnApplicationsOf, usePermissions } from "@/lib/permissions";
import {
	deleteRepository,
	getGitProviderIconClass,
	getGitProviderIconPath,
	syncRepository,
	type Repository,
} from "@/lib/repositories";
import { cn, formatInterval } from "@/lib/utils";
import { DeleteResourceItem, DetailRow, ResourceIdentity, ResourceMenu } from "./resource";

export function getTriggerLabel(repository: Repository): string {
	if (repository.syncType === "polling" && repository.pollingIntervalSeconds) {
		return m.cardPollingEvery({ interval: formatInterval(repository.pollingIntervalSeconds) });
	}
	return getSyncTypeLabel(repository.syncType);
}

function RepositoryDetails({ repository }: { repository: Repository }) {
	const { data } = useFetch<ApplicationListItem[]>("/applications");
	const apps = data?.filter((app) => app.repositoryId === repository.id);
	return (
		<>
			<dl className="divide-y border-y">
				<DetailRow label={m.columnStatus()}>
					<RepositoryStatusBadge status={repository.syncStatus} />
				</DetailRow>
				<DetailRow label={m.columnSyncType()}>{getTriggerLabel(repository)}</DetailRow>
				<DetailRow label={m.columnLastSync()}>
					<RelativeTime value={repository.lastSyncedAt} />
				</DetailRow>
				<DetailRow label={m.columnAuthMethod()}>{repository.authMethod}</DetailRow>
				<DetailRow label={m.columnCreatedAt()}>
					<RelativeTime value={repository.createdAt} />
				</DetailRow>
				<DetailRow label={m.navApplications()}>{repository.appCount}</DetailRow>
			</dl>
			{repository.syncStatus === "failed" && repository.lastSyncError && (
				<p className="text-sm wrap-anywhere text-destructive">{repository.lastSyncError}</p>
			)}
			{apps && apps.length > 0 && (
				<ul className="space-y-2">
					{apps.map((app) => (
						<li key={app.id}>
							<Link
								className="text-primary hover:underline wrap-anywhere"
								to="/applications/$id"
								params={{ id: app.id }}
							>
								{app.name}
							</Link>
						</li>
					))}
				</ul>
			)}
		</>
	);
}

function RepositoryUrl({ url }: { url: string }) {
	return (
		<a
			href={url}
			target="_blank"
			rel="noopener noreferrer"
			className="flex items-center gap-1 hover:text-primary"
			title={url}
		>
			<span className="truncate">{url}</span>
			<ExternalLink className="size-3 shrink-0" />
		</a>
	);
}

function repositoryDetails(repository: Repository) {
	return {
		description: <RepositoryUrl url={repository.url} />,
		content: <RepositoryDetails repository={repository} />,
	};
}

export function RepositoryIdentity({
	repository,
	card = false,
}: {
	repository: Repository;
	card?: boolean;
}) {
	return (
		<ResourceIdentity
			name={repository.name}
			card={card}
			details={repositoryDetails(repository)}
			icon={
				<img
					src={getGitProviderIconPath(repository.provider)}
					alt={m.gitProviderAlt()}
					className={cn("size-5", getGitProviderIconClass(repository.provider))}
				/>
			}
			subtitle={
				card ? (
					<span className="font-mono text-[0.6875rem]" title={repository.url}>
						{repository.url.replace(/^[a-z]+:\/\//, "")}
					</span>
				) : (
					<RepositoryUrl url={repository.url} />
				)
			}
		/>
	);
}

export function useRepositoryActions(repository: Repository) {
	const [triggering, setTriggering] = useState(false);
	const { can } = usePermissions();
	const canOnApplicationsOf = useCanOnApplicationsOf("repositoryId");
	const canSync =
		can("repository", "sync", repository.id) &&
		canOnApplicationsOf(repository.id, "deploy", repository.appCount);
	const canDelete =
		can("repository", "delete", repository.id) &&
		canOnApplicationsOf(repository.id, "delete", repository.appCount);
	const pending = triggering || repository.syncStatus === "syncing";

	async function sync() {
		setTriggering(true);
		try {
			await syncRepository(repository.id);
			toast.add({ type: "success", title: m.syncTriggered() });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedTriggerSync(),
			});
		} finally {
			setTriggering(false);
		}
	}

	async function handleDelete() {
		try {
			await deleteRepository(repository.id);
			toast.add({ type: "success", title: m.repositoryDeleted({ name: repository.name }) });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedDeleteRepository(),
			});
		}
	}

	return { canSync, pending, sync, canDelete, handleDelete };
}

export function RepositoryActions({
	repository,
	actions,
}: {
	repository: Repository;
	actions: ReturnType<typeof useRepositoryActions>;
}) {
	const { canSync, pending, sync, canDelete, handleDelete } = actions;
	return (
		<ResourceMenu name={repository.name} details={repositoryDetails(repository)}>
			{canSync && (
				<DropdownMenuItem onClick={sync} disabled={pending}>
					<RefreshCw />
					{m.sync()}
				</DropdownMenuItem>
			)}
			<DropdownMenuItem
				render={
					<Link to="/repositories/$id/settings/auth" params={{ id: repository.id }}>
						<Settings />
						{m.settings()}
					</Link>
				}
			/>
			{canDelete && (
				<DeleteResourceItem
					onConfirm={handleDelete}
					title={m.deleteRepositoryTitle()}
					description={m.deleteRepositoryDescription({ name: repository.name })}
				/>
			)}
		</ResourceMenu>
	);
}

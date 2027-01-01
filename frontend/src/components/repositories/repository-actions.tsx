import { Link } from "@tanstack/react-router";
import { ExternalLink, RefreshCw, Settings } from "lucide-react";
import { GitProviderIcon } from "@/components/repositories/git-provider-icon";
import { syncTypeLabel } from "@/components/repositories/repository-sync-type";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { toast } from "@/components/ui/toast";
import { m } from "@/lib/paraglide/messages";
import { useCanOnApplicationsOf } from "@/hooks/use-can-on-applications-of";
import { usePermissions } from "@/lib/permissions";
import { deleteRepository, syncRepository, type Repository } from "@/lib/repositories";
import { formatInterval } from "@/lib/utils";
import {
	DeleteResourceItem,
	ResourceIdentity,
	ResourceMenu,
} from "@/components/resources/resource-actions";
import { toastError } from "@/components/toast-error";
import { useToastAction } from "@/components/use-toast-action";

export function getTriggerLabel(repository: Repository): string {
	if (repository.syncType === "polling" && repository.pollingIntervalSeconds) {
		return m.cardPollingEvery({ interval: formatInterval(repository.pollingIntervalSeconds) });
	}
	return syncTypeLabel(repository.syncType);
}

export function RepositoryUrl({ url }: { url: string }) {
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
			details={{ to: "/repositories/$id", id: repository.id }}
			icon={
				<GitProviderIcon
					provider={repository.provider}
					alt={m.gitProviderAlt()}
					className="size-5"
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
	const { can } = usePermissions();
	const canOnApplicationsOf = useCanOnApplicationsOf("repositoryId");
	const canSync =
		can("repository", "sync", repository.id) &&
		canOnApplicationsOf(repository.id, "deploy", repository.appCount);
	const canDelete =
		can("repository", "delete", repository.id) &&
		canOnApplicationsOf(repository.id, "delete", repository.appCount);
	const syncAction = useToastAction(() => syncRepository(repository.id), {
		success: m.syncTriggered(),
		error: m.failedTriggerSync(),
	});
	const pending = syncAction.pending || repository.syncStatus === "syncing";

	async function handleDelete() {
		try {
			await deleteRepository(repository.id);
			toast.add({ type: "success", title: m.repositoryDeleted({ name: repository.name }) });
		} catch (err) {
			toastError(err, m.failedDeleteRepository());
		}
	}

	return { canSync, pending, sync: syncAction.run, canDelete, handleDelete };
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
		<ResourceMenu name={repository.name} details={{ to: "/repositories/$id", id: repository.id }}>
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

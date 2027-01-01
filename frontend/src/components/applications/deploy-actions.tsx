import { ChevronDown, GitPullRequestArrow, ImageDown, Rocket } from "lucide-react";
import { ServiceActionsButton } from "@/components/applications/service-actions-button";
import { useDeployApplication } from "@/components/applications/use-deploy-application";
import { Button } from "@/components/ui/button";
import { ButtonGroup } from "@/components/ui/button-group";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { useToastAction } from "@/components/use-toast-action";
import { pullApplicationImages, SyncStatus, type Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { useCanOnApplicationsOf } from "@/hooks/use-can-on-applications-of";
import { usePermissions } from "@/lib/permissions";
import { syncRepository, useRepository } from "@/lib/repositories";
import { cn } from "@/lib/utils";

export function DeployActions({ application }: { application: Application }) {
	const { id, repositoryId } = application;
	const { can } = usePermissions();
	const canOnApplicationsOf = useCanOnApplicationsOf("repositoryId");
	const canDeploy = can("application", "deploy", id);
	const canPullImages = can("application", "pull_images", id);
	const maySyncRepository = can("repository", "sync", repositoryId);
	// Syncing redeploys every application of the repository
	const { data: repository } = useRepository(maySyncRepository ? repositoryId : null);
	const canSyncRepository =
		maySyncRepository && canOnApplicationsOf(repositoryId, "deploy", repository?.appCount);

	const deploy = useDeployApplication(id);
	const sync = useToastAction(() => syncRepository(repositoryId), {
		success: m.syncTriggered(),
		error: m.failedTriggerSync(),
	});
	const pull = useToastAction(() => pullApplicationImages(id), {
		success: m.imagePullStarted(),
		error: m.failedPullImages(),
	});
	const inProgress =
		deploy.pending || sync.pending || pull.pending || application.syncStatus === SyncStatus.Syncing;
	const rolledBack = application.rolledBackAt !== null;

	if (!canDeploy && !canPullImages && !canSyncRepository) {
		return null;
	}

	return (
		<div className="flex flex-wrap items-center gap-2">
			{canDeploy && <ServiceActionsButton application={application} />}
			<ButtonGroup>
				{canDeploy && (
					<Tooltip>
						<TooltipTrigger
							render={
								<Button
									onClick={deploy.run}
									disabled={inProgress}
									className={cn(
										"bg-clip-border",
										(canPullImages || canSyncRepository) && "border-r-primary-foreground/30",
									)}
								>
									<span className="mr-2 inline-flex overflow-hidden">
										<Rocket
											className={`h-4 w-4 ${inProgress ? "motion-safe:animate-rocket-launch" : ""}`}
										/>
									</span>
									{inProgress ? m.deploying() : m.deploy()}
								</Button>
							}
						/>
						<TooltipContent>{m.deployCurrentVersionDescription()}</TooltipContent>
					</Tooltip>
				)}
				{(canPullImages || canSyncRepository) && (
					<DropdownMenu>
						<DropdownMenuTrigger
							render={
								<Button
									size={canDeploy ? "icon" : "default"}
									aria-label={canDeploy ? m.deployOptions() : undefined}
									disabled={inProgress}
									className="bg-clip-border"
								/>
							}
						>
							{!canDeploy && m.actions()}
							<ChevronDown className="h-4 w-4" />
						</DropdownMenuTrigger>
						<DropdownMenuContent align="end" className="w-72">
							{canSyncRepository && (
								<DropdownMenuItem onClick={sync.run} className="items-start cursor-pointer">
									<GitPullRequestArrow className="mt-0.5 h-4 w-4" />
									<div className="flex flex-col gap-0.5">
										<span>{m.syncRepository()}</span>
										<span className="text-xs text-muted-foreground">
											{m.syncRepositoryDescription()}
										</span>
									</div>
								</DropdownMenuItem>
							)}
							{canPullImages && (
								<DropdownMenuItem
									onClick={pull.run}
									disabled={rolledBack}
									className="items-start cursor-pointer"
								>
									<ImageDown className="mt-0.5 h-4 w-4" />
									<div className="flex flex-col gap-0.5">
										<span>{m.pullImages()}</span>
										<span className="text-xs text-muted-foreground">
											{rolledBack ? m.pullImagesRolledBack() : m.pullImagesDescription()}
										</span>
									</div>
								</DropdownMenuItem>
							)}
						</DropdownMenuContent>
					</DropdownMenu>
				)}
			</ButtonGroup>
		</div>
	);
}

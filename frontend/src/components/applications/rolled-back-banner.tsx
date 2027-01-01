import { RotateCw, TriangleAlert } from "lucide-react";
import { useDeployApplication } from "@/components/applications/use-deploy-application";
import { Button } from "@/components/ui/button";
import { useToastAction } from "@/components/use-toast-action";
import { resumeApplicationAutoSync, SyncStatus, type Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { cn, shortCommit } from "@/lib/utils";

export function RolledBackBanner({ application }: { application: Application }) {
	const deploy = useDeployApplication(application.id);
	const resume = useToastAction(() => resumeApplicationAutoSync(application.id), {
		success: m.autoSyncResumed(),
		error: m.failedResumeAutoSync(),
	});
	const { can } = usePermissions();

	if (!application.rolledBackAt) {
		return null;
	}

	const desired = shortCommit(application.commit) || "—";
	// A failed image update is rolled back to the same commit with older images.
	const imagesRolledBack = application.rolledBackCommit === application.commit;
	const running = imagesRolledBack
		? m.rolledBackImages({ commit: desired })
		: m.rolledBackRunning({
				running: application.rolledBackCommit ? shortCommit(application.rolledBackCommit) : "—",
				desired,
			});
	let autoSync = m.rolledBackAutoSyncSkips({ desired });
	if (application.autoSyncPaused) {
		autoSync = m.rolledBackAutoSyncPaused();
	} else if (imagesRolledBack) {
		autoSync = m.rolledBackAutoSyncWaits();
	}
	const description = `${running} ${autoSync}`;
	const deploymentInProgress = deploy.pending || application.syncStatus === SyncStatus.Syncing;
	const canDeploy = can("application", "deploy", application.id);
	const canResume = application.autoSyncPaused && can("application", "rollback", application.id);

	return (
		<div
			role="status"
			className="flex flex-col gap-4 rounded-xl border border-amber-500/40 bg-amber-500/5 p-4 sm:flex-row sm:items-center sm:justify-between"
		>
			<div className="min-w-0 space-y-1">
				<p className="flex items-center gap-2 font-semibold text-amber-700 dark:text-amber-400">
					<TriangleAlert className="size-4 shrink-0" />
					{m.rolledBackTitle()}
				</p>
				<p className="text-sm text-muted-foreground">{description}</p>
				{application.rolledBackReason ? (
					<p
						className="line-clamp-2 text-xs text-muted-foreground"
						title={application.rolledBackReason}
					>
						{m.rolledBackReason({ reason: application.rolledBackReason })}
					</p>
				) : null}
			</div>
			{canDeploy || canResume ? (
				<div className="flex shrink-0 flex-wrap gap-2">
					{canDeploy ? (
						<Button variant="outline" disabled={deploymentInProgress} onClick={deploy.run}>
							<RotateCw className={cn(deploymentInProgress && "motion-safe:animate-spin")} />
							{m.retryDeploy()}
						</Button>
					) : null}
					{canResume ? (
						<Button variant="outline" disabled={resume.pending} onClick={resume.run}>
							{m.resumeAutoSync()}
						</Button>
					) : null}
				</div>
			) : null}
		</div>
	);
}

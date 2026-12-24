import { createFileRoute } from "@tanstack/react-router";
import ErrorAlert from "@/components/alerts/error-alert";
import { ApplicationInfo } from "@/components/applications/application-info";
import { ApplicationLoader } from "@/components/applications/application-loader";
import {
	HealthStatusBadge,
	SyncStatusBadge,
} from "@/components/applications/application-status-badge";
import { CatchUpBanner } from "@/components/applications/catch-up-banner";
import { ComposeFileTabs } from "@/components/applications/compose-file-tabs";
import { DeployActions } from "@/components/applications/deploy-actions";
import { RolledBackBanner } from "@/components/applications/rolled-back-banner";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import type { Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/applications/$id/details")({
	component: ApplicationDetailsPage,
	head: () => ({
		meta: [
			{
				title: `${m.pageApplications()} - ${m.details()}`,
			},
		],
	}),
});

function ApplicationDetailsPage() {
	const { id } = Route.useParams();

	return (
		<ApplicationLoader id={id} heights={["h-14", "h-36", "h-96"]}>
			{({ application }) => (
				<div className="space-y-6">
					<RolledBackBanner application={application} />
					{application.lastSyncError && !application.rolledBackAt && (
						<ErrorAlert title={m.syncFailed()} error={application.lastSyncError} />
					)}
					<CatchUpBanner application={application} />
					<ApplicationHeader application={application} />
					<ApplicationInfo application={application} />
					<ComposeFileTabs application={application} />
				</div>
			)}
		</ApplicationLoader>
	);
}

function ApplicationHeader({ application }: { application: Application }) {
	return (
		<div className="flex flex-col lg:flex-row lg:items-start justify-between gap-4">
			<div className="flex min-w-0 items-start gap-4">
				<div className="flex size-14 shrink-0 items-center justify-center rounded-xl bg-muted ring-1 ring-foreground/5 ring-inset">
					<StaticLucideIcon name={application.icon} className="size-7 text-primary" />
				</div>
				<div className="min-w-0 space-y-1.5">
					<h1 className="text-2xl leading-8 font-semibold tracking-tight wrap-break-word">
						{application.name}
					</h1>
					<div className="flex flex-wrap items-center gap-2">
						<SyncStatusBadge app={application} />
						<HealthStatusBadge status={application.healthStatus} />
					</div>
				</div>
			</div>
			<DeployActions application={application} />
		</div>
	);
}

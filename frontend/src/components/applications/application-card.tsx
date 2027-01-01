import {
	ApplicationIdentity,
	ApplicationActions,
} from "@/components/applications/application-actions";
import { Server } from "lucide-react";
import {
	getHealthStatusLabel,
	getSyncStatusLabel,
} from "@/components/applications/application-status-badge";
import { RelativeTime } from "@/components/relative-time";
import {
	getCatchUpState,
	HealthStatus,
	SyncStatus,
	type ApplicationListItem,
} from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import type { StatusTone } from "@/lib/status-tone";
import { CardError, ResourceCard, ResourceFlow } from "@/components/resources/resource-card";

const syncState: Record<SyncStatus, StatusTone> = {
	[SyncStatus.Synced]: "ok",
	[SyncStatus.OutOfSync]: "warning",
	[SyncStatus.Syncing]: "progress",
	[SyncStatus.Unknown]: "unknown",
};

const healthState: Record<HealthStatus, StatusTone> = {
	[HealthStatus.Healthy]: "ok",
	[HealthStatus.Unhealthy]: "error",
	[HealthStatus.Degraded]: "warning",
	[HealthStatus.Stopped]: "error",
	[HealthStatus.Unknown]: "unknown",
};

export function ApplicationCard({ app }: { app: ApplicationListItem }) {
	const catchUpState = getCatchUpState(app);

	return (
		<ResourceCard
			identity={<ApplicationIdentity app={app} card />}
			actions={<ApplicationActions app={app} />}
			footer={
				<>
					<span className="flex min-w-0 items-center gap-1.5">
						<Server className="size-3.5 shrink-0" />
						<span className="truncate">{app.agentName}</span>
					</span>
					<RelativeTime
						value={app.lastSyncedAt}
						className="relative"
						format={(time) => m.overviewRepositoriesLastSynced({ time })}
					/>
				</>
			}
		>
			<ResourceFlow
				stages={[
					{
						label: m.cardStageRevision(),
						value: app.commit ? app.commit.slice(0, 7) : m.notAvailableShort(),
						title: app.commit || undefined,
						state: app.commit ? "info" : "unknown",
						mono: true,
					},
					{
						label: m.cardStageSync(),
						value: getSyncStatusLabel(app.syncStatus, catchUpState),
						state: catchUpState ? "warning" : syncState[app.syncStatus],
					},
					{
						label: m.cardStageHealth(),
						value: getHealthStatusLabel(app.healthStatus),
						state: healthState[app.healthStatus],
					},
				]}
			/>
			{app.lastSyncError ? <CardError message={app.lastSyncError} className="mt-3" /> : null}
		</ResourceCard>
	);
}

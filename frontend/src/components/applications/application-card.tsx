import {
	ApplicationIdentity,
	ApplicationActions,
} from "@/components/applications/application-actions";
import { Server } from "lucide-react";
import { RelativeTime } from "@/components/relative-time";
import { healthIndicator, syncIndicator } from "@/lib/application-status";
import type { ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { CardError, ResourceCard, ResourceFlow } from "@/components/resources/resource-card";
import { shortCommit } from "@/lib/utils";

export function ApplicationCard({ app }: { app: ApplicationListItem }) {
	const sync = syncIndicator(app);
	const health = healthIndicator(app.healthStatus);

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
						value: app.commit ? shortCommit(app.commit) : m.notAvailableShort(),
						title: app.commit || undefined,
						state: app.commit ? "info" : "unknown",
						mono: true,
					},
					{
						label: m.cardStageSync(),
						value: sync.label(),
						state: sync.tone,
					},
					{
						label: m.cardStageHealth(),
						value: health.label(),
						state: health.tone,
					},
				]}
			/>
			{app.lastSyncError ? <CardError message={app.lastSyncError} className="mt-3" /> : null}
		</ResourceCard>
	);
}

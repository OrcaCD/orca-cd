import { Braces, Download, LogsIcon, ShieldAlert } from "lucide-react";
import { useState } from "react";
import { InspectPanel } from "@/components/applications/monitoring/inspect-panel";
import { LogsPanel } from "@/components/logs/logs-panel";
import { LogsToolbar, useLogsControls } from "@/components/logs/logs-toolbar";
import { buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader } from "@/components/ui/card";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { containerUrl, type ContainerInfo } from "@/lib/application-containers";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";

type PanelTab = "logs" | "inspect";

export function ContainerPanel({
	applicationId,
	container,
}: {
	applicationId: string;
	container: ContainerInfo;
}) {
	const { can } = usePermissions();
	const [tab, setTab] = useState<PanelTab>("logs");
	const controls = useLogsControls();
	const [followedId, setFollowedId] = useState(container.id);

	if (followedId !== container.id) {
		setFollowedId(container.id);
		controls.setFollow(true);
	}

	if (!can("application", "inspect", applicationId)) {
		return (
			<Card>
				<CardContent className="flex items-start gap-3 text-sm text-muted-foreground">
					<ShieldAlert className="mt-0.5 size-4 shrink-0" />
					<p>{m.monitoringPanelNoPermission()}</p>
				</CardContent>
			</Card>
		);
	}

	return (
		<Card>
			<Tabs value={tab} onValueChange={(value) => setTab(value as PanelTab)}>
				<CardHeader className="flex flex-wrap items-center justify-between gap-3">
					<TabsList className="group-data-horizontal/tabs:h-9">
						<TabsTrigger value="logs" className="px-3">
							<LogsIcon />
							{m.monitoringLogs()}
						</TabsTrigger>
						<TabsTrigger value="inspect" className="px-3">
							<Braces />
							{m.monitoringInspect()}
						</TabsTrigger>
					</TabsList>
					{tab === "logs" ? (
						<LogsToolbar controls={controls}>
							<a
								href={`${containerUrl(applicationId, container.id)}/logs/download`}
								download
								className={buttonVariants({ variant: "outline" })}
							>
								<Download />
								{m.monitoringLogsDownload()}
							</a>
						</LogsToolbar>
					) : null}
				</CardHeader>
				<CardContent>
					<TabsContent value="logs">
						{container.logDriver === "none" ? (
							<p className="text-sm text-muted-foreground">{m.monitoringLogsDriverNone()}</p>
						) : (
							<LogsPanel
								streamUrl={`${containerUrl(applicationId, container.id)}/logs/stream`}
								runId={container.startedAt ?? ""}
								controls={controls}
								filterHint={m.monitoringLogsFilterHint()}
								emptyText={m.monitoringLogsEmpty()}
							/>
						)}
					</TabsContent>
					<TabsContent value="inspect">
						<InspectPanel applicationId={applicationId} container={container} />
					</TabsContent>
				</CardContent>
			</Tabs>
		</Card>
	);
}

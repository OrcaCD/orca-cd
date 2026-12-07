import { Cable, Cpu, ListOrdered } from "lucide-react";
import type { ReactNode } from "react";
import { DiscretePips, Mono, StatRow, SubGroupLabel } from "@/components/diagnostics/primitives";
import { Metric, OverviewCardHeader, type MetricTone } from "@/components/overview/overview-card";
import { Card, CardContent } from "@/components/ui/card";
import {
	formatCount,
	type DiagnosticsConnections,
	type DiagnosticsProcess,
	type DiagnosticsQueue,
} from "@/lib/diagnostics";
import { m } from "@/lib/paraglide/messages";
import { getLocale } from "@/lib/paraglide/runtime";
import { cn, formatBytes, formatDuration, formatInterval } from "@/lib/utils";

function ProcessMetricCell({
	label,
	monoSub,
	value,
	hint,
}: {
	label: string;
	monoSub?: string;
	value: ReactNode;
	hint?: string;
}) {
	return (
		<div className="flex items-start justify-between gap-3 py-2 first:pt-0 last:pb-0 lg:flex-col lg:gap-0.5 lg:py-0 xl:flex-row xl:items-start xl:justify-between xl:py-2.5 xl:first:pt-0 xl:last:pb-0">
			<div className="min-w-0">
				<div className="text-muted-foreground text-xs lg:text-xs xl:text-sm xl:text-foreground">
					{label}
				</div>
				{monoSub ? (
					<code className="text-muted-foreground font-mono text-[11px]">{monoSub}</code>
				) : null}
			</div>
			<div className="flex flex-col items-end gap-0.5 text-right lg:items-start lg:text-left xl:items-end xl:text-right">
				<div className="text-sm font-medium tabular-nums">{value}</div>
				{hint ? <span className="text-muted-foreground text-xs tabular-nums">{hint}</span> : null}
			</div>
		</div>
	);
}

export function ProcessCard({ process }: { process: DiagnosticsProcess }) {
	const startedDate = new Date(process.startedAt);
	const startedLabel = Number.isNaN(startedDate.getTime())
		? "—"
		: startedDate.toLocaleString(getLocale());

	return (
		<Card className="lg:col-span-2 xl:col-span-1">
			<OverviewCardHeader
				icon={Cpu}
				title={m.diagnosticsProcessTitle()}
				description={m.diagnosticsProcessStarted({ time: startedLabel })}
			/>
			<CardContent className="flex flex-1 flex-col gap-4">
				<Metric
					value={formatDuration(process.uptimeSeconds * 1000)}
					label={m.diagnosticsProcessUptime()}
				/>
				<div className="divide-border border-border grid grid-cols-1 border-t pt-3 max-lg:divide-y lg:grid-cols-4 lg:gap-4 xl:grid-cols-1 xl:gap-0 xl:divide-y">
					<ProcessMetricCell
						label={m.diagnosticsProcessMemory()}
						value={formatBytes(process.heapAllocBytes)}
						hint={m.diagnosticsProcessReserved({ size: formatBytes(process.sysBytes) })}
					/>
					<ProcessMetricCell
						label={m.diagnosticsProcessGoroutines()}
						value={formatCount(process.goroutines)}
					/>
					<ProcessMetricCell
						label={m.diagnosticsProcessCpus()}
						monoSub="GOMAXPROCS"
						value={formatCount(process.cpus)}
					/>
					<ProcessMetricCell
						label={m.diagnosticsProcessGoRuntime()}
						value={<Mono>{process.goVersion}</Mono>}
					/>
				</div>
			</CardContent>
		</Card>
	);
}

export function QueueCard({ queue }: { queue: DiagnosticsQueue }) {
	const ratio = queue.capacity > 0 ? Math.min(1, queue.queued / queue.capacity) : 0;
	const tone: MetricTone =
		queue.capacity > 0 && queue.queued >= queue.capacity
			? "error"
			: queue.capacity > 0 && queue.queued >= Math.ceil(queue.capacity * 0.75)
				? "warning"
				: "default";

	return (
		<Card>
			<OverviewCardHeader
				icon={ListOrdered}
				title={m.diagnosticsQueueTitle()}
				description={m.diagnosticsQueueDescription()}
			/>
			<CardContent className="flex flex-1 flex-col gap-4">
				<Metric
					value={`${formatCount(queue.queued)} / ${formatCount(queue.capacity)}`}
					label={m.diagnosticsQueueQueued()}
					tone={tone}
				/>
				<div className="space-y-1.5">
					<div className="bg-muted h-2 overflow-hidden rounded-full" aria-hidden="true">
						<div
							className={cn(
								"h-full rounded-full transition-[width]",
								tone === "error"
									? "bg-red-500"
									: tone === "warning"
										? "bg-amber-500"
										: "bg-primary",
							)}
							style={{ width: `${Math.round(ratio * 100)}%` }}
						/>
					</div>
					<p className="text-muted-foreground text-xs tabular-nums">
						{m.diagnosticsQueueProcessed({ count: formatCount(queue.processed) })}
					</p>
				</div>
				<div className="divide-border border-border divide-y border-t pt-3">
					<StatRow
						label={m.diagnosticsQueueWorkers()}
						value={
							<>
								<DiscretePips total={queue.workers} active={queue.activeWorkers} />
								<span>
									{m.diagnosticsQueueWorkersBusy({
										busy: queue.activeWorkers,
										total: queue.workers,
									})}
								</span>
							</>
						}
					/>
					<StatRow
						label={m.diagnosticsQueueDropped()}
						value={formatCount(queue.dropped)}
						tone={queue.dropped > 0 ? "warning" : "default"}
					/>
					<StatRow
						label={m.diagnosticsQueueTimeout()}
						value={formatInterval(queue.jobTimeoutSeconds)}
					/>
				</div>
			</CardContent>
		</Card>
	);
}

export function ConnectionsCard({ connections }: { connections: DiagnosticsConnections }) {
	const agentsTone: MetricTone =
		connections.agentsTotal > 0 && connections.agentsConnected === 0
			? "error"
			: connections.agentsConnected < connections.agentsTotal
				? "warning"
				: "default";

	const totalPending =
		connections.pendingDeletes +
		connections.pendingEnvLists +
		connections.pendingEnvUpdates +
		connections.pendingContainerLists +
		connections.pendingContainerInspects;

	const pendingParts: string[] = [];
	if (connections.pendingDeletes > 0) {
		pendingParts.push(
			m.diagnosticsConnectionsPendingDelete({ count: formatCount(connections.pendingDeletes) }),
		);
	}
	const pendingEnv = connections.pendingEnvLists + connections.pendingEnvUpdates;
	if (pendingEnv > 0) {
		pendingParts.push(m.diagnosticsConnectionsPendingEnv({ count: formatCount(pendingEnv) }));
	}
	const pendingContainers =
		connections.pendingContainerLists + connections.pendingContainerInspects;
	if (pendingContainers > 0) {
		pendingParts.push(
			m.diagnosticsConnectionsPendingContainer({ count: formatCount(pendingContainers) }),
		);
	}

	const busiestAgentWarn =
		connections.maxStreamsPerAgent > 0 &&
		connections.busiestAgentStreams >= Math.max(1, connections.maxStreamsPerAgent - 2);
	const busiestUserWarn =
		connections.sseMaxPerUser > 0 &&
		connections.sseBusiestUserStreams >= Math.max(1, connections.sseMaxPerUser - 2);

	return (
		<Card>
			<OverviewCardHeader
				icon={Cable}
				title={m.diagnosticsConnectionsTitle()}
				description={m.diagnosticsConnectionsDescription()}
			/>
			<CardContent className="flex flex-1 flex-col gap-4">
				<Metric
					value={`${formatCount(connections.agentsConnected)} / ${formatCount(connections.agentsTotal)}`}
					label={m.diagnosticsConnectionsAgentsConnected()}
					tone={agentsTone}
				/>
				<div className="divide-border divide-y">
					<div>
						<SubGroupLabel first>{m.diagnosticsConnectionsGroupAgents()}</SubGroupLabel>
						<div className="divide-border divide-y">
							<StatRow
								label={m.diagnosticsConnectionsStreams()}
								value={m.diagnosticsConnectionsStreamsValue({
									logs: formatCount(connections.logStreams),
									stats: formatCount(connections.statsStreams),
								})}
								hint={m.diagnosticsConnectionsBusiestAgent({
									count: connections.busiestAgentStreams,
									max: connections.maxStreamsPerAgent,
								})}
								hintTone={busiestAgentWarn ? "warning" : "default"}
							/>
							<StatRow
								label={m.diagnosticsConnectionsPendingRequests()}
								value={formatCount(totalPending)}
								hint={pendingParts.length > 0 ? pendingParts.join(" · ") : undefined}
							/>
							<StatRow
								label={m.diagnosticsConnectionsDroppedMessages()}
								value={formatCount(connections.droppedWsMessages)}
								tone={connections.droppedWsMessages > 0 ? "warning" : "default"}
							/>
						</div>
					</div>
					<div>
						<SubGroupLabel>{m.diagnosticsConnectionsGroupBrowsers()}</SubGroupLabel>
						<div className="divide-border divide-y">
							<StatRow
								label={m.diagnosticsConnectionsEventStreams()}
								value={formatCount(connections.sseStreams)}
								hint={
									connections.sseUniqueUsers === 1
										? m.diagnosticsConnectionsUsersHintSingle({
												busiest: connections.sseBusiestUserStreams,
												max: connections.sseMaxPerUser,
											})
										: m.diagnosticsConnectionsUsersHint({
												users: formatCount(connections.sseUniqueUsers),
												busiest: connections.sseBusiestUserStreams,
												max: connections.sseMaxPerUser,
											})
								}
								hintTone={busiestUserWarn ? "warning" : "default"}
							/>
							<StatRow
								label={m.diagnosticsConnectionsDroppedEvents()}
								value={formatCount(connections.droppedSseEvents)}
								tone={connections.droppedSseEvents > 0 ? "warning" : "default"}
							/>
						</div>
					</div>
				</div>
			</CardContent>
		</Card>
	);
}

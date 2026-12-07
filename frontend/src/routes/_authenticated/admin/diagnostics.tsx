import { createFileRoute, Link } from "@tanstack/react-router";
import {
	ArrowRight,
	Cable,
	CalendarClock,
	Check,
	CircleCheck,
	ClipboardCopy,
	Cpu,
	Database,
	Info,
	ListOrdered,
	RotateCw,
	TriangleAlert,
	Workflow,
	type LucideIcon,
} from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";
import ErrorAlert from "@/components/alerts/error-alert";
import { CardStackSkeleton } from "@/components/collection-states";
import { Metric, OverviewCardHeader, type MetricTone } from "@/components/overview/overview-card";
import { RelativeTime } from "@/components/relative-time";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { toast } from "@/components/ui/toast";
import { useFetch } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import {
	buildDiagnosticsAttentionItems,
	buildDiagnosticsReport,
	formatAbsoluteTime,
	formatBytes,
	formatCount,
	formatDurationMs,
	formatStartedAt,
	formatUptime,
	isPollerStalled,
	isWalLarge,
	toDiagnosticsAutoRefresh,
	useDiagnosticsAutoRefresh,
	type AdminDiagnostics,
	type DiagnosticsAttentionItem,
	type DiagnosticsConnections,
	type DiagnosticsDatabase,
	type DiagnosticsMaintenance,
	type DiagnosticsProcess,
	type DiagnosticsQueue,
	type DiagnosticsWorkers,
} from "@/lib/diagnostics";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";

export const Route = createFileRoute("/_authenticated/admin/diagnostics")({
	component: AdminDiagnosticsPage,
	head: () => ({
		meta: [
			{
				title: `${m.admin()} - ${m.diagnostics()}`,
			},
		],
	}),
});

const MAX_ATTENTION_ITEMS = 5;

const toneTextClass: Record<MetricTone, string> = {
	default: "",
	ok: "text-emerald-700 dark:text-emerald-400",
	warning: "text-amber-700 dark:text-amber-400",
	error: "text-red-600 dark:text-red-400",
};

function Mono({ children }: { children: ReactNode }) {
	return (
		<code className="bg-muted rounded px-1.5 py-0.5 font-mono text-xs break-all">{children}</code>
	);
}

function SubGroupLabel({ children, first = false }: { children: ReactNode; first?: boolean }) {
	return (
		<div
			className={cn(
				"text-muted-foreground text-xs font-medium",
				first ? "pb-1.5" : "border-border mt-2 border-t pt-3 pb-1.5",
			)}
		>
			{children}
		</div>
	);
}

function StatRow({
	label,
	monoSub,
	sub,
	value,
	hint,
	tone = "default",
	hintTone = "default",
}: {
	label: ReactNode;
	monoSub?: string;
	sub?: ReactNode;
	value: ReactNode;
	hint?: ReactNode;
	tone?: MetricTone;
	hintTone?: MetricTone;
}) {
	return (
		<div className="flex items-start justify-between gap-4 py-2.5 first:pt-0 last:pb-0">
			<div className="min-w-0">
				<div className="text-sm">{label}</div>
				{monoSub ? (
					<code className="text-muted-foreground font-mono text-[11px]">{monoSub}</code>
				) : null}
				{sub ? <div className="text-muted-foreground text-xs">{sub}</div> : null}
			</div>
			<div className="flex shrink-0 flex-col items-end gap-0.5 text-right">
				<div
					className={cn(
						"flex items-center gap-1.5 text-sm font-medium tabular-nums",
						toneTextClass[tone],
					)}
				>
					{value}
				</div>
				{hint ? (
					<span
						className={cn(
							"text-xs tabular-nums",
							hintTone === "default" ? "text-muted-foreground" : toneTextClass[hintTone],
						)}
					>
						{hint}
					</span>
				) : null}
			</div>
		</div>
	);
}

function DetailCard({
	title,
	description,
	icon: Icon,
	children,
}: {
	title: string;
	description?: string;
	icon: LucideIcon;
	children: ReactNode;
}) {
	return (
		<Card>
			<CardHeader className="gap-0.5">
				<CardTitle className="flex items-center gap-2 text-sm font-medium">
					<Icon className="text-muted-foreground size-4" aria-hidden="true" />
					{title}
				</CardTitle>
				{description ? <CardDescription className="text-xs">{description}</CardDescription> : null}
			</CardHeader>
			<CardContent>{children}</CardContent>
		</Card>
	);
}

function DiscretePips({
	total,
	active,
	idle = 0,
	warn = false,
}: {
	total: number;
	active: number;
	idle?: number;
	warn?: boolean;
}) {
	return (
		<span className="inline-flex items-center gap-1" aria-hidden="true">
			{Array.from({ length: total }, (_, index) => {
				const isActive = index < active;
				const isIdle = !isActive && index < active + idle;
				return (
					<span
						key={index}
						className={cn(
							"size-2 rounded-full",
							isActive
								? warn
									? "bg-amber-500 dark:bg-amber-400"
									: "bg-primary"
								: isIdle
									? "bg-primary/35"
									: "bg-muted ring-foreground/10 ring-1 ring-inset",
						)}
					/>
				);
			})}
		</span>
	);
}

function AdminDiagnosticsPage() {
	const { auth } = useAuth();
	const { autoRefresh, setAutoRefresh } = useDiagnosticsAutoRefresh();
	const isDemo = Boolean(auth.profile?.demo);

	const { data, error, isLoading, mutate } = useFetch<AdminDiagnostics>("/admin/diagnostics", {
		refreshInterval: !isDemo && autoRefresh === "5s" ? 5000 : 0,
		revalidateOnFocus: false,
	});

	const [manualRefreshing, setManualRefreshing] = useState(false);
	const [copied, setCopied] = useState(false);
	const [fallbackReport, setFallbackReport] = useState<string | null>(null);
	const copyTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
	useEffect(() => {
		return () => {
			if (copyTimeoutRef.current) {
				clearTimeout(copyTimeoutRef.current);
			}
		};
	}, []);

	const handleManualRefresh = async () => {
		setManualRefreshing(true);
		try {
			await mutate();
		} finally {
			setManualRefreshing(false);
		}
	};

	const handleCopyReport = async () => {
		if (!data) {
			return;
		}
		const report = buildDiagnosticsReport(data);
		try {
			if (!navigator.clipboard?.writeText) {
				setFallbackReport(report);
				return;
			}
			await navigator.clipboard.writeText(report);
			setCopied(true);
			if (copyTimeoutRef.current) {
				clearTimeout(copyTimeoutRef.current);
			}
			copyTimeoutRef.current = setTimeout(() => setCopied(false), 2000);
			toast.add({ type: "success", title: m.diagnosticsCopySuccess() });
		} catch {
			setFallbackReport(report);
		}
	};

	const attentionItems = data ? buildDiagnosticsAttentionItems(data) : [];
	const refreshFailed = Boolean(error && data);
	const initialLoading = isLoading && !data;

	return (
		<div className="flex flex-col gap-6">
			{/* Toolbar */}
			<div className="flex flex-wrap items-center justify-between gap-3">
				<div className="flex min-h-8 items-center gap-2">
					{refreshFailed ? (
						<span className="flex items-center gap-1.5 text-xs font-medium text-amber-700 dark:text-amber-400">
							<TriangleAlert className="size-3.5 shrink-0" aria-hidden="true" />
							{m.diagnosticsRefreshFailed()}
						</span>
					) : data && attentionItems.length === 0 ? (
						<span className="flex items-center gap-1.5 text-xs font-medium text-emerald-700 dark:text-emerald-400">
							<CircleCheck className="size-3.5 shrink-0" aria-hidden="true" />
							{m.diagnosticsNoIssues()}
						</span>
					) : null}
				</div>

				<div className="flex flex-wrap items-center gap-2">
					{data?.demo ? <Badge variant="secondary">{m.diagnosticsSampleData()}</Badge> : null}
					{data ? (
						<span className="text-muted-foreground text-xs tabular-nums">
							{m.diagnosticsUpdatedAt({ time: formatAbsoluteTime(data.generatedAt) })}
						</span>
					) : null}

					{!isDemo && !data?.demo ? (
						<div className="flex items-center gap-1.5">
							<span className="text-muted-foreground hidden text-xs sm:inline">
								{m.diagnosticsAutoRefresh()}
							</span>
							<ToggleGroup
								variant="outline"
								size="sm"
								spacing={0}
								disabled={initialLoading}
								aria-label={m.diagnosticsAutoRefresh()}
								value={[autoRefresh]}
								onValueChange={(values) => {
									const next = toDiagnosticsAutoRefresh(values[0]);
									if (next) {
										setAutoRefresh(next);
									}
								}}
							>
								<ToggleGroupItem value="off">{m.diagnosticsAutoRefreshOff()}</ToggleGroupItem>
								<ToggleGroupItem value="5s">{m.diagnosticsAutoRefresh5s()}</ToggleGroupItem>
							</ToggleGroup>
						</div>
					) : null}

					<Button
						variant="outline"
						size="sm"
						disabled={initialLoading || manualRefreshing}
						aria-label={m.diagnosticsRefresh()}
						onClick={() => void handleManualRefresh()}
					>
						<RotateCw className={cn(manualRefreshing && "motion-safe:animate-spin")} />
						<span className="max-sm:hidden">{m.diagnosticsRefresh()}</span>
					</Button>

					<Button
						variant="outline"
						size="sm"
						disabled={!data}
						aria-label={m.diagnosticsCopyReport()}
						onClick={() => void handleCopyReport()}
					>
						{copied ? <Check /> : <ClipboardCopy />}
						<span className="max-sm:hidden">
							{copied ? m.diagnosticsCopied() : m.diagnosticsCopyReport()}
						</span>
					</Button>
				</div>
			</div>

			{initialLoading ? (
				<>
					<CardStackSkeleton
						label={m.diagnosticsLoading()}
						heights={["h-48", "h-48", "h-48"]}
						className="lg:grid-cols-2 xl:grid-cols-3"
					/>
					<CardStackSkeleton heights={["h-72", "h-72"]} className="xl:grid-cols-[3fr_2fr]" />
				</>
			) : error && !data ? (
				<div className="space-y-3">
					<ErrorAlert
						title={m.diagnosticsLoadFailed()}
						description={error instanceof Error ? error.message : undefined}
					/>
					<Button variant="outline" size="sm" onClick={() => void mutate()}>
						<RotateCw />
						{m.diagnosticsRetry()}
					</Button>
				</div>
			) : data ? (
				<>
					{attentionItems.length > 0 ? <DiagnosticsAttentionCard items={attentionItems} /> : null}

					<QuietConfigNotes data={data} />

					{/* Row 1: Pulse */}
					<div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-3">
						<ProcessCard process={data.process} />
						<QueueCard queue={data.queue} />
						<ConnectionsCard connections={data.connections} />
					</div>

					{/* Row 2: Detail */}
					<div className="grid gap-4 xl:grid-cols-[3fr_2fr]">
						<DatabaseCard database={data.database} />
						<div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-1">
							<WorkersCard workers={data.workers} generatedAt={data.generatedAt} />
							<MaintenanceCard maintenance={data.maintenance} />
						</div>
					</div>
				</>
			) : null}

			<ResponsiveDialog
				open={fallbackReport !== null}
				onOpenChange={(open) => {
					if (!open) {
						setFallbackReport(null);
					}
				}}
			>
				<ResponsiveDialogContent className="sm:max-w-2xl">
					<ResponsiveDialogHeader>
						<ResponsiveDialogTitle>{m.diagnosticsCopyDialogTitle()}</ResponsiveDialogTitle>
						<ResponsiveDialogDescription>
							{m.diagnosticsCopyDialogDescription()}
						</ResponsiveDialogDescription>
					</ResponsiveDialogHeader>
					<textarea
						readOnly
						aria-label={m.diagnosticsCopyDialogTitle()}
						value={fallbackReport ?? ""}
						onFocus={(e) => e.currentTarget.select()}
						className="bg-muted text-foreground border-input h-72 w-full resize-none rounded-md border p-3 font-mono text-xs focus:outline-none"
					/>
				</ResponsiveDialogContent>
			</ResponsiveDialog>
		</div>
	);
}

function DiagnosticsAttentionCard({ items }: { items: DiagnosticsAttentionItem[] }) {
	return (
		<Card className="gap-0 py-0 ring-amber-500/35 dark:ring-amber-400/25">
			<div className="flex items-center gap-2 border-b border-amber-500/20 bg-amber-500/8 px-4 py-2.5 dark:bg-amber-400/6">
				<TriangleAlert
					className="size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				/>
				<h2 className="text-sm font-medium">
					{items.length === 1
						? m.diagnosticsAttentionSingle()
						: m.diagnosticsAttentionMultiple({ count: items.length })}
				</h2>
			</div>
			<ul className="divide-y">
				{items.slice(0, MAX_ATTENTION_ITEMS).map((item) => (
					<li
						key={item.id}
						className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-2.5"
					>
						<div className="flex min-w-0 flex-1 items-center gap-2.5">
							<span
								className={cn(
									"size-2 shrink-0 rounded-full",
									item.severity === "error"
										? "bg-red-500 dark:bg-red-400"
										: "bg-amber-500 dark:bg-amber-400",
								)}
								aria-hidden="true"
							/>
							<div className="flex min-w-0 flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
								<span className="text-sm font-medium">{item.title}</span>
								<span
									className="text-muted-foreground min-w-0 truncate text-xs"
									title={item.reason}
								>
									{item.reason}
								</span>
							</div>
						</div>
						<div className="flex shrink-0 items-center gap-2">
							{item.envVar ? <Mono>{item.envVar}</Mono> : null}
							{item.linkTo && item.linkLabel ? (
								<Button
									variant="ghost"
									size="sm"
									nativeButton={false}
									render={<Link to={item.linkTo} />}
								>
									<span>{item.linkLabel}</span>
									<ArrowRight />
								</Button>
							) : null}
						</div>
					</li>
				))}
			</ul>
			{items.length > MAX_ATTENTION_ITEMS ? (
				<p className="text-muted-foreground border-t px-4 py-2 text-xs">
					{m.diagnosticsAttentionMore({ count: items.length - MAX_ATTENTION_ITEMS })}
				</p>
			) : null}
		</Card>
	);
}

function QuietConfigNotes({ data }: { data: AdminDiagnostics }) {
	const notes: { key: string; envVar: string; text: string }[] = [];
	if (!data.config.proxyHeaderDetected && data.config.trustedProxiesCount === 0) {
		notes.push({
			key: "trusted-proxies",
			envVar: "TRUSTED_PROXIES",
			text: m.diagnosticsQuietTrustedProxies(),
		});
	}
	if (data.config.allowedIpsCount === 0) {
		notes.push({
			key: "allowed-ips",
			envVar: "ALLOWED_IPS",
			text: m.diagnosticsQuietAllowedIps(),
		});
	}
	if (notes.length === 0) {
		return null;
	}
	return (
		<div className="flex flex-col gap-1">
			{notes.map((note) => (
				<p key={note.key} className="text-muted-foreground flex items-start gap-1.5 text-xs">
					<Info className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
					<span>
						<Mono>{note.envVar}</Mono> {note.text}
					</span>
				</p>
			))}
		</div>
	);
}

function ProcessCard({ process }: { process: DiagnosticsProcess }) {
	return (
		<Card className="lg:col-span-2 xl:col-span-1">
			<OverviewCardHeader
				icon={Cpu}
				title={m.diagnosticsProcessTitle()}
				description={m.diagnosticsProcessStarted({ time: formatStartedAt(process.startedAt) })}
			/>
			<CardContent className="flex flex-1 flex-col gap-4">
				<Metric value={formatUptime(process.uptimeSeconds)} label={m.diagnosticsProcessUptime()} />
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

function QueueCard({ queue }: { queue: DiagnosticsQueue }) {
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
						value={formatUptime(queue.jobTimeoutSeconds)}
					/>
				</div>
			</CardContent>
		</Card>
	);
}

function ConnectionsCard({ connections }: { connections: DiagnosticsConnections }) {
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

function DatabaseCard({ database }: { database: DiagnosticsDatabase }) {
	const walWarn = isWalLarge(database);
	const poolFull = database.pool.maxOpen > 0 && database.pool.inUse >= database.pool.maxOpen;

	return (
		<DetailCard
			icon={Database}
			title={m.diagnosticsDatabaseTitle()}
			description={m.diagnosticsDatabaseDescription()}
		>
			<div className="grid gap-6 lg:grid-cols-2 xl:grid-cols-1">
				<div>
					<SubGroupLabel first>{m.diagnosticsDatabaseGroupFiles()}</SubGroupLabel>
					<div className="divide-border divide-y">
						<StatRow
							label={m.diagnosticsDatabaseFile()}
							monoSub="hub.db"
							value={formatBytes(database.sizeBytes)}
						/>
						<StatRow
							label={m.diagnosticsDatabaseWal()}
							monoSub="hub.db-wal"
							value={formatBytes(database.walBytes)}
							tone={walWarn ? "warning" : "default"}
							hint={walWarn ? m.diagnosticsDatabaseWalBehind() : undefined}
							hintTone={walWarn ? "warning" : "default"}
						/>
						<StatRow
							label={m.diagnosticsDatabaseReclaimable()}
							value={formatBytes(database.reclaimableBytes)}
							hint={
								database.freelistPages === 1
									? m.diagnosticsDatabaseFreePagesSingle()
									: m.diagnosticsDatabaseFreePages({
											count: formatCount(database.freelistPages),
										})
							}
						/>
						<StatRow
							label={m.diagnosticsDatabaseSchemaVersion()}
							value={
								<>
									<span>v{database.schemaVersion}</span>
									{database.schemaDirty ? (
										<Badge variant="destructive">{m.diagnosticsDatabaseSchemaDirty()}</Badge>
									) : null}
								</>
							}
						/>
					</div>

					<SubGroupLabel>{m.diagnosticsDatabaseGroupPool()}</SubGroupLabel>
					<div className="divide-border divide-y">
						<StatRow
							label={m.diagnosticsDatabaseConnections()}
							value={
								<DiscretePips
									total={Math.max(1, database.pool.maxOpen)}
									active={database.pool.inUse}
									idle={database.pool.idle}
									warn={poolFull}
								/>
							}
							hint={m.diagnosticsDatabasePoolSummary({
								inUse: database.pool.inUse,
								idle: database.pool.idle,
							})}
							hintTone={poolFull ? "warning" : "default"}
						/>
						{database.pool.waitCount > 0 ? (
							<StatRow
								label={m.diagnosticsDatabasePoolWaits()}
								value={m.diagnosticsDatabasePoolWaitsValue({
									count: formatCount(database.pool.waitCount),
									duration: formatDurationMs(database.pool.waitDurationMs),
								})}
							/>
						) : null}
					</div>
				</div>

				<div>
					<SubGroupLabel first>{m.diagnosticsDatabaseGroupTables()}</SubGroupLabel>
					<div className="divide-border divide-y">
						<StatRow
							label={m.diagnosticsDatabaseTableEvents()}
							monoSub="application_events"
							value={formatCount(database.tables.applicationEvents)}
						/>
						<StatRow
							label={m.diagnosticsDatabaseTableAudit()}
							monoSub="audit_logs"
							value={formatCount(database.tables.auditLogs)}
						/>
						<StatRow
							label={m.diagnosticsDatabaseTableHealth()}
							monoSub="application_health_changes"
							value={formatCount(database.tables.applicationHealthChanges)}
							hint={m.diagnosticsDatabaseRetention30d()}
						/>
						<StatRow
							label={m.diagnosticsDatabaseTableDeployments()}
							monoSub="application_deployments"
							value={formatCount(database.tables.applicationDeployments)}
						/>
						<StatRow
							label={m.diagnosticsDatabaseTableGha()}
							monoSub="github_actions_triggers"
							value={formatCount(database.tables.githubActionsTriggers)}
							hint={m.diagnosticsDatabaseRetention24h()}
						/>
					</div>
				</div>
			</div>
		</DetailCard>
	);
}

function WorkersCard({
	workers,
	generatedAt,
}: {
	workers: DiagnosticsWorkers;
	generatedAt: string;
}) {
	const stalled = isPollerStalled(workers.poller, generatedAt);

	return (
		<DetailCard icon={Workflow} title={m.diagnosticsWorkersTitle()}>
			<div className="divide-border divide-y">
				<StatRow
					label={m.diagnosticsWorkersPoller()}
					value={
						workers.poller.pollingRepos === 1
							? m.diagnosticsWorkersPollerValueSingle({
									syncing: formatCount(workers.poller.activeSyncs),
								})
							: m.diagnosticsWorkersPollerValue({
									repos: formatCount(workers.poller.pollingRepos),
									syncing: formatCount(workers.poller.activeSyncs),
								})
					}
					tone={stalled ? "warning" : "default"}
					hint={
						<>
							{workers.poller.lastTickAt ? (
								<RelativeTime
									value={workers.poller.lastTickAt}
									format={(time) => m.diagnosticsWorkersPollerLastTick({ time })}
								/>
							) : (
								m.diagnosticsWorkersPollerNotTicked()
							)}
							{workers.poller.rejectedManualSyncs > 0
								? ` · ${m.diagnosticsWorkersPollerRejected({ count: formatCount(workers.poller.rejectedManualSyncs) })}`
								: null}
						</>
					}
					hintTone={stalled ? "warning" : "default"}
				/>
				<StatRow
					label={m.diagnosticsWorkersDebouncer()}
					value={m.diagnosticsWorkersDebouncerValue({
						pending: formatCount(workers.imagePullDebouncer.pending),
					})}
					hint={
						workers.imagePullDebouncer.coalesced === 1
							? m.diagnosticsWorkersDebouncerCoalescedSingle()
							: m.diagnosticsWorkersDebouncerCoalesced({
									count: formatCount(workers.imagePullDebouncer.coalesced),
								})
					}
				/>
				<StatRow
					label={m.diagnosticsWorkersHealthGate()}
					value={m.diagnosticsWorkersHealthGateValue({
						verifying: formatCount(workers.healthGate.verifying),
					})}
					hint={
						workers.healthGate.waitingForOfflineAgent > 0
							? m.diagnosticsWorkersHealthGateUnavailable({
									count: formatCount(workers.healthGate.waitingForOfflineAgent),
								})
							: undefined
					}
					hintTone={workers.healthGate.waitingForOfflineAgent > 0 ? "warning" : "default"}
				/>
			</div>
		</DetailCard>
	);
}

function MaintenanceStatusValue({
	startedAt,
	intervalSeconds,
	lastRunAt,
	lastError,
}: {
	startedAt: string | null;
	intervalSeconds: number;
	lastRunAt: string | null;
	lastError: string | null;
}) {
	if (lastError) {
		return (
			<>
				<span
					className="size-2 shrink-0 rounded-full bg-red-500 dark:bg-red-400"
					aria-hidden="true"
				/>
				<span className="text-red-600 dark:text-red-400">{m.diagnosticsMaintenanceFailed()}</span>
			</>
		);
	}
	if (lastRunAt) {
		return (
			<>
				<span
					className="size-2 shrink-0 rounded-full bg-emerald-500 dark:bg-emerald-400"
					aria-hidden="true"
				/>
				<RelativeTime value={lastRunAt} />
			</>
		);
	}
	const firstRunAt =
		startedAt && intervalSeconds > 0
			? new Date(new Date(startedAt).getTime() + intervalSeconds * 1000)
			: null;
	return (
		<>
			<span className="bg-muted-foreground/40 size-2 shrink-0 rounded-full" aria-hidden="true" />
			<span className="text-muted-foreground font-normal">
				{firstRunAt && !Number.isNaN(firstRunAt.getTime()) ? (
					<RelativeTime
						value={firstRunAt}
						future
						format={(time) => m.diagnosticsMaintenanceFirstRunIn({ time })}
					/>
				) : (
					m.diagnosticsMaintenancePending()
				)}
			</span>
		</>
	);
}

function MaintenanceCard({ maintenance }: { maintenance: DiagnosticsMaintenance }) {
	const { vacuum, healthHistoryPruner, githubTriggersPruner } = maintenance;

	return (
		<DetailCard icon={CalendarClock} title={m.diagnosticsMaintenanceTitle()}>
			<div className="divide-border divide-y">
				<StatRow
					label={m.diagnosticsMaintenanceVacuum()}
					sub={m.diagnosticsMaintenanceVacuumCadence()}
					value={
						<MaintenanceStatusValue
							startedAt={vacuum.startedAt}
							intervalSeconds={vacuum.intervalSeconds}
							lastRunAt={vacuum.lastRunAt}
							lastError={vacuum.lastError}
						/>
					}
					hint={
						vacuum.lastRunAt && !vacuum.lastError
							? m.diagnosticsMaintenanceVacuumHint({
									duration: formatDurationMs(vacuum.lastDurationMs),
								})
							: undefined
					}
				/>
				<StatRow
					label={m.diagnosticsMaintenanceHealthPruner()}
					sub={m.diagnosticsMaintenanceHealthPrunerCadence()}
					value={
						<MaintenanceStatusValue
							startedAt={healthHistoryPruner.startedAt}
							intervalSeconds={healthHistoryPruner.intervalSeconds}
							lastRunAt={healthHistoryPruner.lastRunAt}
							lastError={healthHistoryPruner.lastError}
						/>
					}
					hint={
						healthHistoryPruner.lastRunAt && !healthHistoryPruner.lastError
							? healthHistoryPruner.lastPrunedRows === 1
								? m.diagnosticsMaintenancePrunedRowsSingle()
								: m.diagnosticsMaintenancePrunedRows({
										count: formatCount(healthHistoryPruner.lastPrunedRows),
									})
							: undefined
					}
				/>
				<StatRow
					label={m.diagnosticsMaintenanceGhaPruner()}
					sub={m.diagnosticsMaintenanceGhaPrunerCadence()}
					value={
						<MaintenanceStatusValue
							startedAt={githubTriggersPruner.startedAt}
							intervalSeconds={githubTriggersPruner.intervalSeconds}
							lastRunAt={githubTriggersPruner.lastRunAt}
							lastError={githubTriggersPruner.lastError}
						/>
					}
					hint={
						githubTriggersPruner.lastRunAt && !githubTriggersPruner.lastError
							? githubTriggersPruner.lastPrunedRows === 1
								? m.diagnosticsMaintenancePrunedRowsSingle()
								: m.diagnosticsMaintenancePrunedRows({
										count: formatCount(githubTriggersPruner.lastPrunedRows),
									})
							: undefined
					}
				/>
			</div>
		</DetailCard>
	);
}

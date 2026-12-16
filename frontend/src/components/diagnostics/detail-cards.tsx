import { CalendarClock, Database, Workflow } from "lucide-react";
import {
	DetailCard,
	DiscretePips,
	StatRow,
	SubGroupLabel,
} from "@/components/diagnostics/primitives";
import { RelativeTime } from "@/components/relative-time";
import { Badge } from "@/components/ui/badge";
import {
	formatCount,
	formatDurationMs,
	isPollerStalled,
	isWalLarge,
	type DiagnosticsDatabase,
	type DiagnosticsMaintenance,
	type DiagnosticsWorkers,
} from "@/lib/diagnostics";
import { m } from "@/lib/paraglide/messages";
import { formatBytes } from "@/lib/utils";

export function DatabaseCard({ database }: { database: DiagnosticsDatabase }) {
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

export function WorkersCard({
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

export function MaintenanceCard({ maintenance }: { maintenance: DiagnosticsMaintenance }) {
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

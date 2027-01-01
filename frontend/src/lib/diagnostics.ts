import { m } from "@/lib/paraglide/messages";
import { getLocale } from "@/lib/paraglide/runtime";

export interface DiagnosticsProcess {
	startedAt: string;
	uptimeSeconds: number;
	goVersion: string;
	cpus: number;
	goroutines: number;
	heapAllocBytes: number;
	sysBytes: number;
}

export interface DiagnosticsQueue {
	queued: number;
	capacity: number;
	workers: number;
	activeWorkers: number;
	processed: number;
	dropped: number;
	jobTimeoutSeconds: number;
}

export interface DiagnosticsConnections {
	agentsConnected: number;
	agentsTotal: number;
	logStreams: number;
	statsStreams: number;
	maxStreamsPerAgent: number;
	busiestAgentStreams: number;
	pendingDeletes: number;
	pendingEnvLists: number;
	pendingEnvUpdates: number;
	pendingContainerLists: number;
	pendingContainerInspects: number;
	droppedWsMessages: number;
	sseStreams: number;
	sseUniqueUsers: number;
	sseBusiestUserStreams: number;
	sseMaxPerUser: number;
	droppedSseEvents: number;
}

interface DiagnosticsPool {
	maxOpen: number;
	open: number;
	inUse: number;
	idle: number;
	waitCount: number;
	waitDurationMs: number;
}

interface DiagnosticsTables {
	applicationEvents: number;
	auditLogs: number;
	applicationHealthChanges: number;
	applicationDeployments: number;
	githubActionsTriggers: number;
}

export interface DiagnosticsDatabase {
	sizeBytes: number;
	walBytes: number;
	freelistPages: number;
	reclaimableBytes: number;
	schemaVersion: number;
	schemaDirty: boolean;
	pool: DiagnosticsPool;
	tables: DiagnosticsTables;
}

interface DiagnosticsPoller {
	pollingRepos: number;
	activeSyncs: number;
	intervalSeconds: number;
	lastTickAt: string | null;
	rejectedManualSyncs: number;
}

interface DiagnosticsImagePullDebouncer {
	pending: number;
	coalesced: number;
}

interface DiagnosticsHealthGate {
	verifying: number;
	waitingForOfflineAgent: number;
}

export interface DiagnosticsWorkers {
	poller: DiagnosticsPoller;
	imagePullDebouncer: DiagnosticsImagePullDebouncer;
	healthGate: DiagnosticsHealthGate;
}

export interface DiagnosticsJob {
	intervalSeconds: number;
	startedAt: string | null;
	lastRunAt: string | null;
	lastError: string | null;
}

interface DiagnosticsVacuum extends DiagnosticsJob {
	lastDurationMs: number;
}

interface DiagnosticsPruner extends DiagnosticsJob {
	retentionSeconds: number;
	lastPrunedRows: number;
}

export interface DiagnosticsMaintenance {
	vacuum: DiagnosticsVacuum;
	healthHistoryPruner: DiagnosticsPruner;
	githubTriggersPruner: DiagnosticsPruner;
}

interface DiagnosticsConfig {
	trustedProxiesCount: number;
	allowedIpsCount: number;
	skipAgentVersionCheck: boolean;
	allowDowngrade: boolean;
	proxyHeaderDetected: boolean;
}

export interface DiagnosticsAgentIssue {
	name: string;
	version: string;
}

interface DiagnosticsAgentCapabilityIssue {
	name: string;
	missing: string[];
}

interface DiagnosticsAgentIssues {
	incompatibleAgents: DiagnosticsAgentIssue[];
	outdatedAgents: DiagnosticsAgentIssue[];
	missingCapabilities: DiagnosticsAgentCapabilityIssue[];
}

export interface AdminDiagnostics {
	generatedAt: string;
	demo: boolean;
	version: string;
	commit: string;
	process: DiagnosticsProcess;
	queue: DiagnosticsQueue;
	connections: DiagnosticsConnections;
	database: DiagnosticsDatabase;
	workers: DiagnosticsWorkers;
	maintenance: DiagnosticsMaintenance;
	config: DiagnosticsConfig;
	agentIssues: DiagnosticsAgentIssues;
}

export function formatCount(value: number): string {
	return value.toLocaleString(getLocale());
}

export function formatDurationMs(ms: number): string {
	const locale = getLocale();
	const roundedMs = Math.max(0, Math.round(ms));
	if (roundedMs < 1000) {
		return `${roundedMs.toLocaleString(locale)} ms`;
	}
	const seconds = roundedMs / 1000;
	const formatted = new Intl.NumberFormat(locale, {
		maximumFractionDigits: seconds >= 10 ? 0 : 1,
	}).format(seconds);
	return `${formatted} s`;
}

// Compare against the server's snapshot timestamp (generatedAt) so stale pages
// with auto-refresh off, demo fixtures, or browser clock skew never trigger false alarms.
export function isPollerStalled(poller: DiagnosticsPoller, generatedAt: string): boolean {
	if (poller.pollingRepos === 0 || !poller.lastTickAt || poller.intervalSeconds <= 0) {
		return false;
	}
	const referenceMs = Date.parse(generatedAt);
	const lastTickMs = Date.parse(poller.lastTickAt);
	if (Number.isNaN(referenceMs) || Number.isNaN(lastTickMs)) {
		return false;
	}
	return referenceMs - lastTickMs > poller.intervalSeconds * 3 * 1000;
}

export function isWalLarge(db: DiagnosticsDatabase): boolean {
	const threshold = Math.max(64 * 1024 * 1024, db.sizeBytes);
	return db.walBytes > threshold;
}

export function isQueueFull(queue: DiagnosticsQueue): boolean {
	return queue.capacity > 0 && queue.queued >= queue.capacity;
}

export const maintenanceJobs: {
	key: keyof DiagnosticsMaintenance;
	label: () => string;
	cadence: () => string;
	/** What went wrong in the report, which doesn't contain the raw error. */
	failure: string;
}[] = [
	{
		key: "vacuum",
		label: () => m.diagnosticsMaintenanceVacuum(),
		cadence: () => m.diagnosticsMaintenanceVacuumCadence(),
		failure: "database vacuum failed",
	},
	{
		key: "healthHistoryPruner",
		label: () => m.diagnosticsMaintenanceHealthPruner(),
		cadence: () => m.diagnosticsMaintenanceHealthPrunerCadence(),
		failure: "health history pruning failed",
	},
	{
		key: "githubTriggersPruner",
		label: () => m.diagnosticsMaintenanceGhaPruner(),
		cadence: () => m.diagnosticsMaintenanceGhaPrunerCadence(),
		failure: "github trigger pruning failed",
	},
];

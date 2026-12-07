import { useCallback, useEffect, useState } from "react";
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

export interface DiagnosticsPool {
	maxOpen: number;
	open: number;
	inUse: number;
	idle: number;
	waitCount: number;
	waitDurationMs: number;
}

export interface DiagnosticsTables {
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

export interface DiagnosticsPoller {
	pollingRepos: number;
	activeSyncs: number;
	intervalSeconds: number;
	lastTickAt: string | null;
	rejectedManualSyncs: number;
}

export interface DiagnosticsImagePullDebouncer {
	pending: number;
	coalesced: number;
}

export interface DiagnosticsHealthGate {
	verifying: number;
	waitingForOfflineAgent: number;
}

export interface DiagnosticsWorkers {
	poller: DiagnosticsPoller;
	imagePullDebouncer: DiagnosticsImagePullDebouncer;
	healthGate: DiagnosticsHealthGate;
}

export interface DiagnosticsVacuum {
	intervalSeconds: number;
	startedAt: string | null;
	lastRunAt: string | null;
	lastDurationMs: number;
	lastError: string | null;
}

export interface DiagnosticsPruner {
	intervalSeconds: number;
	retentionSeconds: number;
	startedAt: string | null;
	lastRunAt: string | null;
	lastPrunedRows: number;
	lastError: string | null;
}

export interface DiagnosticsMaintenance {
	vacuum: DiagnosticsVacuum;
	healthHistoryPruner: DiagnosticsPruner;
	githubTriggersPruner: DiagnosticsPruner;
}

export interface DiagnosticsConfig {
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

export interface DiagnosticsAgentCapabilityIssue {
	name: string;
	missing: string[];
}

export interface DiagnosticsAgentIssues {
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

export type DiagnosticsAutoRefresh = "off" | "5s";

const AUTO_REFRESH_STORAGE_KEY = "orca-diagnostics-auto-refresh";
const DEFAULT_AUTO_REFRESH: DiagnosticsAutoRefresh = "off";

export function toDiagnosticsAutoRefresh(
	value: string | null | undefined,
): DiagnosticsAutoRefresh | null {
	if (value === "off" || value === "5s") {
		return value;
	}
	return null;
}

function getStoredAutoRefresh(): DiagnosticsAutoRefresh {
	if (typeof window === "undefined") {
		return DEFAULT_AUTO_REFRESH;
	}
	try {
		return (
			toDiagnosticsAutoRefresh(window.localStorage.getItem(AUTO_REFRESH_STORAGE_KEY)) ??
			DEFAULT_AUTO_REFRESH
		);
	} catch {
		return DEFAULT_AUTO_REFRESH;
	}
}

function saveAutoRefresh(value: DiagnosticsAutoRefresh): void {
	if (typeof window === "undefined") {
		return;
	}
	try {
		window.localStorage.setItem(AUTO_REFRESH_STORAGE_KEY, value);
	} catch {
		// Ignore storage write failures and keep in-memory state.
	}
}

export function useDiagnosticsAutoRefresh() {
	const [autoRefresh, setAutoRefreshState] = useState<DiagnosticsAutoRefresh>(() =>
		getStoredAutoRefresh(),
	);

	useEffect(() => {
		if (typeof window === "undefined") {
			return;
		}
		const onStorage = (event: StorageEvent) => {
			if (event.key !== AUTO_REFRESH_STORAGE_KEY) {
				return;
			}
			const next = toDiagnosticsAutoRefresh(event.newValue);
			if (next) {
				setAutoRefreshState(next);
			}
		};
		window.addEventListener("storage", onStorage);
		return () => window.removeEventListener("storage", onStorage);
	}, []);

	const setAutoRefresh = useCallback((next: DiagnosticsAutoRefresh) => {
		saveAutoRefresh(next);
		setAutoRefreshState(next);
	}, []);

	return { autoRefresh, setAutoRefresh };
}

const IEC_UNITS = ["B", "KiB", "MiB", "GiB", "TiB"] as const;

export function formatBytes(bytes: number): string {
	const locale = getLocale();
	if (bytes <= 0) {
		return "0 B";
	}
	let value = bytes;
	let unitIndex = 0;
	while (value >= 1024 && unitIndex < IEC_UNITS.length - 1) {
		value /= 1024;
		unitIndex++;
	}
	const fractionDigits = unitIndex === 0 || value >= 100 ? 0 : 1;
	const formatted = new Intl.NumberFormat(locale, {
		maximumFractionDigits: fractionDigits,
	}).format(value);
	return `${formatted} ${IEC_UNITS[unitIndex]}`;
}

export function formatCount(value: number): string {
	return new Intl.NumberFormat(getLocale()).format(value);
}

export function formatUptime(totalSeconds: number): string {
	const seconds = Math.max(0, Math.floor(totalSeconds));
	const days = Math.floor(seconds / 86400);
	const hours = Math.floor((seconds % 86400) / 3600);
	const minutes = Math.floor((seconds % 3600) / 60);
	const secs = seconds % 60;

	if (days > 0) {
		return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
	}
	if (hours > 0) {
		return minutes > 0 ? `${hours}h ${minutes}m` : `${hours}h`;
	}
	if (minutes > 0) {
		return secs > 0 ? `${minutes}m ${secs}s` : `${minutes}m`;
	}
	return `${secs}s`;
}

export function formatDurationMs(ms: number): string {
	const locale = getLocale();
	const roundedMs = Math.max(0, Math.round(ms));
	if (roundedMs < 1000) {
		return `${new Intl.NumberFormat(locale).format(roundedMs)} ms`;
	}
	const seconds = roundedMs / 1000;
	const formatted = new Intl.NumberFormat(locale, {
		maximumFractionDigits: seconds >= 10 ? 0 : 1,
	}).format(seconds);
	return `${formatted} s`;
}

export function formatAbsoluteTime(iso: string): string {
	const date = new Date(iso);
	if (Number.isNaN(date.getTime())) {
		return "—";
	}
	return new Intl.DateTimeFormat(getLocale(), {
		hour: "2-digit",
		minute: "2-digit",
		second: "2-digit",
		hour12: false,
	}).format(date);
}

export function formatStartedAt(iso: string): string {
	const date = new Date(iso);
	if (Number.isNaN(date.getTime())) {
		return "—";
	}
	return new Intl.DateTimeFormat(getLocale(), {
		month: "short",
		day: "numeric",
		hour: "2-digit",
		minute: "2-digit",
		hour12: false,
	}).format(date);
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

export interface DiagnosticsAttentionItem {
	id: string;
	severity: "error" | "warning";
	title: string;
	reason: string;
	envVar?: string;
	linkTo?: "/admin/system-info" | "/agents";
	linkLabel?: string;
}

function summarizeAgentNames(names: string[]): string {
	if (names.length <= 2) {
		return names.join(", ");
	}
	return `${names.slice(0, 2).join(", ")} (+${names.length - 2})`;
}

export function buildDiagnosticsAttentionItems(data: AdminDiagnostics): DiagnosticsAttentionItem[] {
	const items: DiagnosticsAttentionItem[] = [];

	// Errors first
	if (data.queue.capacity > 0 && data.queue.queued >= data.queue.capacity) {
		items.push({
			id: "queue-full",
			severity: "error",
			title: m.diagnosticsWarnQueueFullTitle(),
			reason: m.diagnosticsWarnQueueFullReason({ capacity: data.queue.capacity }),
		});
	}

	if (data.database.schemaDirty) {
		items.push({
			id: "schema-dirty",
			severity: "error",
			title: m.diagnosticsWarnSchemaDirtyTitle(),
			reason: m.diagnosticsWarnSchemaDirtyReason({ version: data.database.schemaVersion }),
		});
	}

	if (data.maintenance.vacuum.lastError) {
		items.push({
			id: "maint-vacuum",
			severity: "error",
			title: m.diagnosticsWarnMaintFailedTitle({ job: m.diagnosticsMaintenanceVacuum() }),
			reason: data.maintenance.vacuum.lastError,
		});
	}
	if (data.maintenance.healthHistoryPruner.lastError) {
		items.push({
			id: "maint-health-pruner",
			severity: "error",
			title: m.diagnosticsWarnMaintFailedTitle({ job: m.diagnosticsMaintenanceHealthPruner() }),
			reason: data.maintenance.healthHistoryPruner.lastError,
		});
	}
	if (data.maintenance.githubTriggersPruner.lastError) {
		items.push({
			id: "maint-gha-pruner",
			severity: "error",
			title: m.diagnosticsWarnMaintFailedTitle({ job: m.diagnosticsMaintenanceGhaPruner() }),
			reason: data.maintenance.githubTriggersPruner.lastError,
		});
	}

	if (data.agentIssues.incompatibleAgents.length > 0) {
		const count = data.agentIssues.incompatibleAgents.length;
		items.push({
			id: "agents-incompatible",
			severity: "error",
			title:
				count === 1
					? m.diagnosticsWarnIncompatibleAgentsSingle()
					: m.diagnosticsWarnIncompatibleAgentsTitle({ count }),
			reason: m.diagnosticsWarnIncompatibleAgentsReason({
				agents: summarizeAgentNames(data.agentIssues.incompatibleAgents.map((a) => a.name)),
			}),
			linkTo: "/agents",
			linkLabel: m.navAgents(),
		});
	}

	// Warnings
	if (data.config.proxyHeaderDetected) {
		items.push({
			id: "untrusted-proxy",
			severity: "warning",
			title: m.diagnosticsWarnUntrustedProxyTitle(),
			reason: m.diagnosticsWarnUntrustedProxyReason(),
			envVar: "TRUSTED_PROXIES",
			linkTo: "/admin/system-info",
			linkLabel: m.adminSystemInfo(),
		});
	}

	if (data.config.skipAgentVersionCheck) {
		items.push({
			id: "skip-agent-version",
			severity: "warning",
			title: m.diagnosticsWarnSkipAgentVersionTitle(),
			reason: m.diagnosticsWarnSkipAgentVersionReason(),
			envVar: "SKIP_AGENT_VERSION_CHECK",
			linkTo: "/admin/system-info",
			linkLabel: m.adminSystemInfo(),
		});
	}

	if (data.config.allowDowngrade) {
		items.push({
			id: "allow-downgrade",
			severity: "warning",
			title: m.diagnosticsWarnAllowDowngradeTitle(),
			reason: m.diagnosticsWarnAllowDowngradeReason(),
			envVar: "ALLOW_DOWNGRADE",
		});
	}

	if (data.agentIssues.outdatedAgents.length > 0) {
		const count = data.agentIssues.outdatedAgents.length;
		items.push({
			id: "agents-outdated",
			severity: "warning",
			title:
				count === 1
					? m.diagnosticsWarnOutdatedAgentsSingle()
					: m.diagnosticsWarnOutdatedAgentsTitle({ count }),
			reason: m.diagnosticsWarnOutdatedAgentsReason({
				agents: summarizeAgentNames(data.agentIssues.outdatedAgents.map((a) => a.name)),
			}),
			linkTo: "/agents",
			linkLabel: m.navAgents(),
		});
	}

	if (data.agentIssues.missingCapabilities.length > 0) {
		const count = data.agentIssues.missingCapabilities.length;
		items.push({
			id: "agents-missing-caps",
			severity: "warning",
			title:
				count === 1
					? m.diagnosticsWarnMissingCapsSingle()
					: m.diagnosticsWarnMissingCapsTitle({ count }),
			reason: m.diagnosticsWarnMissingCapsReason({
				agents: summarizeAgentNames(data.agentIssues.missingCapabilities.map((a) => a.name)),
			}),
			linkTo: "/agents",
			linkLabel: m.navAgents(),
		});
	}

	if (data.queue.dropped > 0) {
		items.push({
			id: "dropped-jobs",
			severity: "warning",
			title:
				data.queue.dropped === 1
					? m.diagnosticsWarnDroppedJobsSingle()
					: m.diagnosticsWarnDroppedJobsTitle({ count: formatCount(data.queue.dropped) }),
			reason: m.diagnosticsWarnDroppedJobsReason({ capacity: data.queue.capacity }),
		});
	}

	if (data.connections.droppedWsMessages > 0) {
		items.push({
			id: "dropped-ws",
			severity: "warning",
			title:
				data.connections.droppedWsMessages === 1
					? m.diagnosticsWarnDroppedWsSingle()
					: m.diagnosticsWarnDroppedWsTitle({
							count: formatCount(data.connections.droppedWsMessages),
						}),
			reason: m.diagnosticsWarnDroppedWsReason(),
		});
	}

	if (data.connections.droppedSseEvents > 0) {
		items.push({
			id: "dropped-sse",
			severity: "warning",
			title:
				data.connections.droppedSseEvents === 1
					? m.diagnosticsWarnDroppedSseSingle()
					: m.diagnosticsWarnDroppedSseTitle({
							count: formatCount(data.connections.droppedSseEvents),
						}),
			reason: m.diagnosticsWarnDroppedSseReason(),
		});
	}

	if (isPollerStalled(data.workers.poller, data.generatedAt)) {
		items.push({
			id: "poller-stalled",
			severity: "warning",
			title: m.diagnosticsWarnPollerStalledTitle(),
			reason: m.diagnosticsWarnPollerStalledReason(),
		});
	}

	return items;
}

function sanitizeReportVersion(version: string): string {
	const cleaned = version.replace(/[^0-9A-Za-z.+-]/g, "").slice(0, 64);
	return cleaned || "unknown";
}

// Builds a redacted Markdown + JSON snapshot safe to paste into GitHub issues.
// Real agent names are anonymized, raw error strings are replaced with generic
// states, and no hostnames, URLs, or IPs are included.
export function buildDiagnosticsReport(data: AdminDiagnostics): string {
	const shortCommit = sanitizeReportVersion(data.commit ? data.commit.slice(0, 7) : "unknown");
	const safeVersion = sanitizeReportVersion(data.version || "dev");
	const headerTitle = data.demo ? "### OrcaCD diagnostics (demo)" : "### OrcaCD diagnostics";
	const summaryLine = [
		`${safeVersion} (${shortCommit})`,
		sanitizeReportVersion(data.process.goVersion),
		`up ${formatUptime(data.process.uptimeSeconds)}`,
		`${data.process.cpus} CPUs`,
		`generated ${data.generatedAt}`,
	].join(" · ");

	const agentIndex = new Map<string, string>();
	const redactAgent = (name: string) => {
		let alias = agentIndex.get(name);
		if (!alias) {
			alias = `agent-${agentIndex.size + 1}`;
			agentIndex.set(name, alias);
		}
		return alias;
	};

	const warnings: string[] = [];
	if (data.config.proxyHeaderDetected) {
		warnings.push("untrusted reverse proxy detected");
	}
	if (data.config.skipAgentVersionCheck) {
		warnings.push("SKIP_AGENT_VERSION_CHECK=true");
	}
	if (data.config.allowDowngrade) {
		warnings.push("ALLOW_DOWNGRADE=true");
	}
	if (data.queue.capacity > 0 && data.queue.queued >= data.queue.capacity) {
		warnings.push(`sync queue full (${data.queue.queued}/${data.queue.capacity})`);
	}
	if (data.queue.dropped > 0) {
		warnings.push(`${data.queue.dropped} sync job(s) dropped`);
	}
	if (data.connections.droppedWsMessages > 0) {
		warnings.push(`${data.connections.droppedWsMessages} WS message(s) dropped`);
	}
	if (data.connections.droppedSseEvents > 0) {
		warnings.push(`${data.connections.droppedSseEvents} SSE event(s) dropped`);
	}
	if (data.database.schemaDirty) {
		warnings.push(`dirty schema v${data.database.schemaVersion}`);
	}
	if (data.agentIssues.incompatibleAgents.length > 0) {
		const list = data.agentIssues.incompatibleAgents
			.map((a) => `${redactAgent(a.name)} (\`${sanitizeReportVersion(a.version)}\`)`)
			.join(", ");
		warnings.push(`${data.agentIssues.incompatibleAgents.length} incompatible agent(s): ${list}`);
	}
	if (data.agentIssues.outdatedAgents.length > 0) {
		const list = data.agentIssues.outdatedAgents
			.map((a) => `${redactAgent(a.name)} (\`${sanitizeReportVersion(a.version)}\`)`)
			.join(", ");
		warnings.push(`${data.agentIssues.outdatedAgents.length} outdated agent(s): ${list}`);
	}
	if (data.agentIssues.missingCapabilities.length > 0) {
		const list = data.agentIssues.missingCapabilities.map((a) => redactAgent(a.name)).join(", ");
		warnings.push(
			`${data.agentIssues.missingCapabilities.length} agent(s) missing capabilities: ${list}`,
		);
	}
	if (data.maintenance.vacuum.lastError) {
		warnings.push("database vacuum failed");
	}
	if (data.maintenance.healthHistoryPruner.lastError) {
		warnings.push("health history pruning failed");
	}
	if (data.maintenance.githubTriggersPruner.lastError) {
		warnings.push("github trigger pruning failed");
	}

	const redactedMaintenance = {
		vacuum: {
			...data.maintenance.vacuum,
			lastError: data.maintenance.vacuum.lastError ? "failed" : null,
		},
		healthHistoryPruner: {
			...data.maintenance.healthHistoryPruner,
			lastError: data.maintenance.healthHistoryPruner.lastError ? "failed" : null,
		},
		githubTriggersPruner: {
			...data.maintenance.githubTriggersPruner,
			lastError: data.maintenance.githubTriggersPruner.lastError ? "failed" : null,
		},
	};

	const redactedPayload = {
		version: safeVersion,
		commit: shortCommit,
		demo: data.demo,
		generatedAt: data.generatedAt,
		process: data.process,
		queue: data.queue,
		connections: data.connections,
		database: data.database,
		workers: data.workers,
		maintenance: redactedMaintenance,
		config: {
			trustedProxies:
				data.config.trustedProxiesCount > 0 ? `set (${data.config.trustedProxiesCount})` : "empty",
			allowedIps:
				data.config.allowedIpsCount > 0 ? `set (${data.config.allowedIpsCount})` : "empty",
			skipAgentVersionCheck: data.config.skipAgentVersionCheck,
			allowDowngrade: data.config.allowDowngrade,
			proxyHeaderDetected: data.config.proxyHeaderDetected,
		},
		agentIssues: {
			incompatibleAgents: data.agentIssues.incompatibleAgents.map((a) => ({
				agent: redactAgent(a.name),
				version: sanitizeReportVersion(a.version),
			})),
			outdatedAgents: data.agentIssues.outdatedAgents.map((a) => ({
				agent: redactAgent(a.name),
				version: sanitizeReportVersion(a.version),
			})),
			missingCapabilities: data.agentIssues.missingCapabilities.map((a) => ({
				agent: redactAgent(a.name),
				missing: a.missing.map((cap) => sanitizeReportVersion(cap)),
			})),
		},
	};

	return [
		headerTitle,
		summaryLine,
		"",
		`**Warnings:** ${warnings.length > 0 ? warnings.join("; ") : "none"}`,
		"",
		"<details><summary>Details (JSON)</summary>",
		"",
		"```json",
		JSON.stringify(redactedPayload, null, 2),
		"```",
		"</details>",
	].join("\n");
}

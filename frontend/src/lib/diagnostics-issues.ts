import {
	formatCount,
	isPollerStalled,
	isQueueFull,
	maintenanceJobs,
	type AdminDiagnostics,
	type DiagnosticsAgentIssue,
} from "@/lib/diagnostics";
import { m } from "@/lib/paraglide/messages";

export interface DiagnosticsIssue {
	id: string;
	severity: "error" | "warning";
	title: string;
	reason: string;
	envVar?: string;
	page?: "/admin/system-info" | "/agents";
	/** The issue in the report, which is shared in public: without agent names or raw errors. */
	redacted: (redact: Redaction) => string;
}

export interface Redaction {
	agent: (name: string) => string;
	version: (version: string) => string;
}

function summarizeAgentNames(agents: { name: string }[]): string {
	const names = agents.map(({ name }) => name);
	if (names.length <= 2) {
		return names.join(", ");
	}
	return `${names.slice(0, 2).join(", ")} (+${names.length - 2})`;
}

function redactedAgents(agents: DiagnosticsAgentIssue[], redact: Redaction): string {
	return agents
		.map(({ name, version }) => `${redact.agent(name)} (\`${redact.version(version)}\`)`)
		.join(", ");
}

/** The errors come before the warnings. */
export function detectDiagnosticsIssues(data: AdminDiagnostics): DiagnosticsIssue[] {
	const { queue, database, maintenance, config, connections } = data;
	const { incompatibleAgents, outdatedAgents, missingCapabilities } = data.agentIssues;
	const issues: DiagnosticsIssue[] = [];

	if (isQueueFull(queue)) {
		issues.push({
			id: "queue-full",
			severity: "error",
			title: m.diagnosticsWarnQueueFullTitle(),
			reason: m.diagnosticsWarnQueueFullReason({ capacity: queue.capacity }),
			redacted: () => `sync queue full (${queue.queued}/${queue.capacity})`,
		});
	}

	if (database.schemaDirty) {
		issues.push({
			id: "schema-dirty",
			severity: "error",
			title: m.diagnosticsWarnSchemaDirtyTitle(),
			reason: m.diagnosticsWarnSchemaDirtyReason({ version: database.schemaVersion }),
			redacted: () => `dirty schema v${database.schemaVersion}`,
		});
	}

	for (const { key, label, failure } of maintenanceJobs) {
		const { lastError } = maintenance[key];
		if (lastError) {
			issues.push({
				id: key,
				severity: "error",
				title: m.diagnosticsWarnMaintFailedTitle({ job: label() }),
				reason: lastError,
				redacted: () => failure,
			});
		}
	}

	if (incompatibleAgents.length > 0) {
		const count = incompatibleAgents.length;
		issues.push({
			id: "agents-incompatible",
			severity: "error",
			title:
				count === 1
					? m.diagnosticsWarnIncompatibleAgentsSingle()
					: m.diagnosticsWarnIncompatibleAgentsTitle({ count }),
			reason: m.diagnosticsWarnIncompatibleAgentsReason({
				agents: summarizeAgentNames(incompatibleAgents),
			}),
			page: "/agents",
			redacted: (redact) =>
				`${count} incompatible agent(s): ${redactedAgents(incompatibleAgents, redact)}`,
		});
	}

	if (config.proxyHeaderDetected) {
		issues.push({
			id: "untrusted-proxy",
			severity: "warning",
			title: m.diagnosticsWarnUntrustedProxyTitle(),
			reason: m.diagnosticsWarnUntrustedProxyReason(),
			envVar: "TRUSTED_PROXIES",
			page: "/admin/system-info",
			redacted: () => "untrusted reverse proxy detected",
		});
	}

	if (config.skipAgentVersionCheck) {
		issues.push({
			id: "skip-agent-version",
			severity: "warning",
			title: m.diagnosticsWarnSkipAgentVersionTitle(),
			reason: m.diagnosticsWarnSkipAgentVersionReason(),
			envVar: "SKIP_AGENT_VERSION_CHECK",
			page: "/admin/system-info",
			redacted: () => "SKIP_AGENT_VERSION_CHECK=true",
		});
	}

	if (config.allowDowngrade) {
		issues.push({
			id: "allow-downgrade",
			severity: "warning",
			title: m.diagnosticsWarnAllowDowngradeTitle(),
			reason: m.diagnosticsWarnAllowDowngradeReason(),
			envVar: "ALLOW_DOWNGRADE",
			redacted: () => "ALLOW_DOWNGRADE=true",
		});
	}

	if (outdatedAgents.length > 0) {
		const count = outdatedAgents.length;
		issues.push({
			id: "agents-outdated",
			severity: "warning",
			title:
				count === 1
					? m.diagnosticsWarnOutdatedAgentsSingle()
					: m.diagnosticsWarnOutdatedAgentsTitle({ count }),
			reason: m.diagnosticsWarnOutdatedAgentsReason({
				agents: summarizeAgentNames(outdatedAgents),
			}),
			page: "/agents",
			redacted: (redact) => `${count} outdated agent(s): ${redactedAgents(outdatedAgents, redact)}`,
		});
	}

	if (missingCapabilities.length > 0) {
		const count = missingCapabilities.length;
		issues.push({
			id: "agents-missing-caps",
			severity: "warning",
			title:
				count === 1
					? m.diagnosticsWarnMissingCapsSingle()
					: m.diagnosticsWarnMissingCapsTitle({ count }),
			reason: m.diagnosticsWarnMissingCapsReason({
				agents: summarizeAgentNames(missingCapabilities),
			}),
			page: "/agents",
			redacted: (redact) =>
				`${count} agent(s) missing capabilities: ${missingCapabilities.map(({ name }) => redact.agent(name)).join(", ")}`,
		});
	}

	if (queue.dropped > 0) {
		issues.push({
			id: "dropped-jobs",
			severity: "warning",
			title:
				queue.dropped === 1
					? m.diagnosticsWarnDroppedJobsSingle()
					: m.diagnosticsWarnDroppedJobsTitle({ count: formatCount(queue.dropped) }),
			reason: m.diagnosticsWarnDroppedJobsReason({ capacity: queue.capacity }),
			redacted: () => `${queue.dropped} sync job(s) dropped`,
		});
	}

	if (connections.droppedWsMessages > 0) {
		issues.push({
			id: "dropped-ws",
			severity: "warning",
			title:
				connections.droppedWsMessages === 1
					? m.diagnosticsWarnDroppedWsSingle()
					: m.diagnosticsWarnDroppedWsTitle({
							count: formatCount(connections.droppedWsMessages),
						}),
			reason: m.diagnosticsWarnDroppedWsReason(),
			redacted: () => `${connections.droppedWsMessages} WS message(s) dropped`,
		});
	}

	if (connections.droppedSseEvents > 0) {
		issues.push({
			id: "dropped-sse",
			severity: "warning",
			title:
				connections.droppedSseEvents === 1
					? m.diagnosticsWarnDroppedSseSingle()
					: m.diagnosticsWarnDroppedSseTitle({
							count: formatCount(connections.droppedSseEvents),
						}),
			reason: m.diagnosticsWarnDroppedSseReason(),
			redacted: () => `${connections.droppedSseEvents} SSE event(s) dropped`,
		});
	}

	if (isPollerStalled(data.workers.poller, data.generatedAt)) {
		issues.push({
			id: "poller-stalled",
			severity: "warning",
			title: m.diagnosticsWarnPollerStalledTitle(),
			reason: m.diagnosticsWarnPollerStalledReason(),
			redacted: () => "sync poller stalled",
		});
	}

	return issues;
}

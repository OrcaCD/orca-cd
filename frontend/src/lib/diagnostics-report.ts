import type { AdminDiagnostics, DiagnosticsMaintenance } from "@/lib/diagnostics";
import { detectDiagnosticsIssues, type Redaction } from "@/lib/diagnostics-issues";
import { formatDuration, shortCommit } from "@/lib/utils";

function sanitizeVersion(version: string): string {
	const cleaned = version.replace(/[^0-9A-Za-z.+-]/g, "").slice(0, 64);
	return cleaned || "unknown";
}

/** Names the agents "agent-1", "agent-2" and so on, the same way in the whole report. */
function createRedaction(): Redaction {
	const aliases = new Map<string, string>();
	return {
		agent: (name) => {
			const alias = aliases.get(name) ?? `agent-${aliases.size + 1}`;
			aliases.set(name, alias);
			return alias;
		},
		version: sanitizeVersion,
	};
}

function redactMaintenance(maintenance: DiagnosticsMaintenance) {
	return Object.fromEntries(
		Object.entries(maintenance).map(([job, state]) => [
			job,
			{ ...state, lastError: state.lastError ? "failed" : null },
		]),
	);
}

function redactList(count: number): string {
	return count > 0 ? `set (${count})` : "empty";
}

// Builds a redacted Markdown + JSON snapshot safe to paste into GitHub issues.
// Real agent names are anonymized, raw error strings are replaced with generic
// states, and no hostnames, URLs, or IPs are included.
export function buildDiagnosticsReport(data: AdminDiagnostics): string {
	const redact = createRedaction();
	const version = sanitizeVersion(data.version || "dev");
	const commit = sanitizeVersion(shortCommit(data.commit));
	const summary = [
		`${version} (${commit})`,
		sanitizeVersion(data.process.goVersion),
		`up ${formatDuration(data.process.uptimeSeconds * 1000)}`,
		`${data.process.cpus} CPUs`,
		`generated ${data.generatedAt}`,
	].join(" · ");
	const warnings = detectDiagnosticsIssues(data).map((issue) => issue.redacted(redact));

	const redactVersions = (agents: { name: string; version: string }[]) =>
		agents.map((agent) => ({
			agent: redact.agent(agent.name),
			version: redact.version(agent.version),
		}));
	const { config } = data;
	const { incompatibleAgents, outdatedAgents, missingCapabilities } = data.agentIssues;
	const payload = {
		version,
		commit,
		demo: data.demo,
		generatedAt: data.generatedAt,
		process: data.process,
		queue: data.queue,
		connections: data.connections,
		database: data.database,
		workers: data.workers,
		maintenance: redactMaintenance(data.maintenance),
		config: {
			trustedProxies: redactList(config.trustedProxiesCount),
			allowedIps: redactList(config.allowedIpsCount),
			skipAgentVersionCheck: config.skipAgentVersionCheck,
			allowDowngrade: config.allowDowngrade,
			proxyHeaderDetected: config.proxyHeaderDetected,
		},
		agentIssues: {
			incompatibleAgents: redactVersions(incompatibleAgents),
			outdatedAgents: redactVersions(outdatedAgents),
			missingCapabilities: missingCapabilities.map((agent) => ({
				agent: redact.agent(agent.name),
				missing: agent.missing.map(sanitizeVersion),
			})),
		},
	};

	return [
		`### OrcaCD diagnostics${data.demo ? " (demo)" : ""}`,
		summary,
		"",
		`**Warnings:** ${warnings.join("; ") || "none"}`,
		"",
		"<details><summary>Details (JSON)</summary>",
		"",
		"```json",
		JSON.stringify(payload, null, 2),
		"```",
		"</details>",
	].join("\n");
}

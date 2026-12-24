import { AgentStatus, type Agent } from "@/lib/agents";
import {
	getCatchUpState,
	HealthStatus,
	SyncStatus,
	type ApplicationListItem,
} from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { shortCommit } from "./utils";
import { healthIndicator, syncIndicator } from "./application-status";
import type { StatusIndicator } from "./status-tone";

export type FleetCategory = "ok" | "syncing" | "outOfSync" | "unhealthy" | "unknown";

// Ordered by severity so the attention list and the status bar show the most
// pressing problems first.
export const fleetCategories: FleetCategory[] = [
	"unhealthy",
	"outOfSync",
	"syncing",
	"unknown",
	"ok",
];

export const fleetCategoryConfig: Record<FleetCategory, StatusIndicator> = {
	ok: {
		label: () => m.applicationsFleetOk(),
		tone: "ok",
	},
	syncing: {
		label: () => m.statusSyncing(),
		tone: "progress",
	},
	outOfSync: {
		label: () => m.statusOutOfSync(),
		tone: "warning",
	},
	// Groups unhealthy, degraded and stopped apps, so it must not claim they are all unhealthy.
	unhealthy: {
		label: () => m.applicationsFleetNotHealthy(),
		tone: "error",
	},
	unknown: {
		label: () => m.unknown(),
		tone: "unknown",
	},
};

export function getFleetCategory(app: ApplicationListItem): FleetCategory {
	// Stopped and degraded apps are (partially) not running, so they need the
	// same attention.
	if (
		app.healthStatus === HealthStatus.Unhealthy ||
		app.healthStatus === HealthStatus.Stopped ||
		app.healthStatus === HealthStatus.Degraded
	) {
		return "unhealthy";
	}
	if (app.syncStatus === SyncStatus.OutOfSync || getCatchUpState(app) !== null) {
		return "outOfSync";
	}
	if (app.syncStatus === SyncStatus.Syncing) {
		return "syncing";
	}
	if (app.syncStatus === SyncStatus.Synced && app.healthStatus === HealthStatus.Healthy) {
		return "ok";
	}
	return "unknown";
}

/** Names the actual state of a single application, where the fleet groups several of them. */
export function getStatusIndicator(app: ApplicationListItem): StatusIndicator {
	const category = getFleetCategory(app);
	if (category === "outOfSync") {
		return syncIndicator(app);
	}
	if (category === "unhealthy") {
		return healthIndicator(app.healthStatus);
	}
	return fleetCategoryConfig[category];
}

export function countFleetCategories(apps: ApplicationListItem[]): Record<FleetCategory, number> {
	const counts: Record<FleetCategory, number> = {
		ok: 0,
		syncing: 0,
		outOfSync: 0,
		unhealthy: 0,
		unknown: 0,
	};
	for (const app of apps) {
		counts[getFleetCategory(app)]++;
	}
	return counts;
}

export interface AttentionItem {
	app: ApplicationListItem;
	category: FleetCategory;
	reason: string;
	agentStatus: AgentStatus;
}

export function getAttentionItems(
	apps: ApplicationListItem[],
	agents: Agent[] | undefined,
): AttentionItem[] {
	// Agents are refreshed on their own when their status changes, so the list may be newer.
	const agentStatuses = new Map(agents?.map((agent) => [agent.id, agent.status]));

	const items: AttentionItem[] = [];
	for (const app of apps) {
		const category = getFleetCategory(app);
		const agentStatus = agentStatuses.get(app.agentId) ?? app.agentStatus;
		const catchUpState = getCatchUpState({ ...app, agentStatus });
		if (
			category !== "unhealthy" &&
			category !== "outOfSync" &&
			!app.lastSyncError &&
			!app.rolledBackAt &&
			agentStatus === AgentStatus.Online
		) {
			continue;
		}

		let reason: string;
		if (app.rolledBackAt) {
			// The error is why the application was rolled back.
			const rolledBack = m.applicationsAttentionRolledBack({
				commit: app.rolledBackCommit ? shortCommit(app.rolledBackCommit) : "—",
			});
			reason = app.lastSyncError ? `${rolledBack}: ${app.lastSyncError}` : rolledBack;
		} else if (app.lastSyncError) {
			reason = app.lastSyncError;
		} else if (agentStatus === AgentStatus.Error) {
			reason = m.applicationsAttentionAgentError({ agent: app.agentName });
		} else if (catchUpState === "waiting_for_reconnect") {
			reason = m.applicationsAttentionCatchUpPending({ agent: app.agentName });
		} else if (catchUpState === "queued") {
			reason = m.applicationsAttentionCatchUpQueued({ agent: app.agentName });
		} else if (agentStatus === AgentStatus.Offline) {
			reason = m.applicationsAttentionAgentOffline({ agent: app.agentName });
		} else if (app.healthStatus === HealthStatus.Stopped) {
			reason = m.applicationsAttentionStopped();
		} else if (app.healthStatus === HealthStatus.Degraded) {
			reason = m.applicationsAttentionDegraded();
		} else if (category === "unhealthy") {
			reason = m.applicationsAttentionUnhealthy();
		} else {
			reason = m.applicationsAttentionOutOfSync();
		}
		items.push({ app, category, reason, agentStatus });
	}

	return items.sort(
		(a, b) => fleetCategories.indexOf(a.category) - fleetCategories.indexOf(b.category),
	);
}

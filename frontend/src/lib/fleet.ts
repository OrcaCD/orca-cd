import { AgentStatus, type Agent } from "@/lib/agents";
import {
	getCatchUpState,
	HealthStatus,
	SyncStatus,
	type ApplicationListItem,
} from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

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

export const fleetCategoryConfig: Record<
	FleetCategory,
	{ label: () => string; dotClass: string; barClass: string }
> = {
	ok: {
		label: () => m.applicationsFleetOk(),
		dotClass: "bg-emerald-500 dark:bg-emerald-400",
		barClass: "bg-emerald-500",
	},
	syncing: {
		label: () => m.statusSyncing(),
		dotClass: "bg-blue-500 dark:bg-blue-400 animate-pulse",
		barClass: "bg-blue-500",
	},
	outOfSync: {
		label: () => m.statusOutOfSync(),
		dotClass: "bg-amber-500 dark:bg-amber-400",
		barClass: "bg-amber-500",
	},
	// Groups unhealthy, degraded and stopped apps, so it must not claim they are all unhealthy.
	unhealthy: {
		label: () => m.applicationsFleetNotHealthy(),
		dotClass: "bg-red-500 dark:bg-red-400",
		barClass: "bg-red-500",
	},
	unknown: {
		label: () => m.unknown(),
		dotClass: "bg-zinc-400",
		barClass: "bg-zinc-500",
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

export interface StatusIndicator {
	label: () => string;
	dotClass: string;
}

// The fleet groups stopped and degraded apps with unhealthy ones, but wherever a single app is
// shown its actual health is named, with degraded apps drawn as a warning instead of an error.
const healthIndicators: Partial<Record<HealthStatus, StatusIndicator>> = {
	[HealthStatus.Unhealthy]: {
		label: () => m.statusUnhealthy(),
		dotClass: fleetCategoryConfig.unhealthy.dotClass,
	},
	[HealthStatus.Stopped]: {
		label: () => m.statusStopped(),
		dotClass: fleetCategoryConfig.unhealthy.dotClass,
	},
	[HealthStatus.Degraded]: {
		label: () => m.statusDegraded(),
		dotClass: fleetCategoryConfig.outOfSync.dotClass,
	},
};

export function getStatusIndicator(app: ApplicationListItem): StatusIndicator {
	const category = getFleetCategory(app);
	const catchUpState = getCatchUpState(app);
	if (category === "outOfSync" && catchUpState) {
		return {
			label: () =>
				catchUpState === "waiting_for_reconnect"
					? m.statusWaitingForReconnect()
					: m.statusQueuedForCatchUp(),
			dotClass: fleetCategoryConfig.outOfSync.dotClass,
		};
	}
	return (
		(category === "unhealthy" ? healthIndicators[app.healthStatus] : undefined) ??
		fleetCategoryConfig[category]
	);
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
	// Until agents are loaded, treat them as online so apps are not flagged
	// as unreachable for a moment.
	const agentStatuses = new Map(agents?.map((agent) => [agent.id, agent.status]));

	const items: AttentionItem[] = [];
	for (const app of apps) {
		const category = getFleetCategory(app);
		const agentStatus = agentStatuses.get(app.agentId) ?? app.agentStatus ?? AgentStatus.Online;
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
				commit: app.rolledBackCommit?.slice(0, 7) ?? "—",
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

import {
	getCatchUpState,
	HealthStatus,
	SyncStatus,
	type CatchUpState,
	type SyncState,
} from "./applications";
import { m } from "./paraglide/messages";
import type { StatusIndicator } from "./status-tone";

const syncIndicators: Record<SyncStatus, StatusIndicator> = {
	[SyncStatus.Synced]: { label: () => m.statusSynced(), tone: "ok" },
	[SyncStatus.OutOfSync]: { label: () => m.statusOutOfSync(), tone: "warning" },
	[SyncStatus.Syncing]: { label: () => m.statusSyncing(), tone: "progress" },
	[SyncStatus.Unknown]: { label: () => m.unknown(), tone: "unknown" },
};

const catchUpIndicators: Record<CatchUpState, StatusIndicator> = {
	waiting_for_reconnect: { label: () => m.statusWaitingForReconnect(), tone: "warning" },
	queued: { label: () => m.statusQueuedForCatchUp(), tone: "warning" },
};

const healthIndicators: Record<HealthStatus, StatusIndicator> = {
	[HealthStatus.Healthy]: { label: () => m.statusHealthy(), tone: "ok" },
	[HealthStatus.Degraded]: { label: () => m.statusDegraded(), tone: "warning" },
	[HealthStatus.Unhealthy]: { label: () => m.statusUnhealthy(), tone: "error" },
	[HealthStatus.Stopped]: { label: () => m.statusStopped(), tone: "error" },
	[HealthStatus.Unknown]: { label: () => m.unknown(), tone: "unknown" },
};

export function syncIndicator(app: SyncState): StatusIndicator {
	const catchUpState = getCatchUpState(app);
	return catchUpState ? catchUpIndicators[catchUpState] : syncIndicators[app.syncStatus];
}

export function healthIndicator(status: HealthStatus): StatusIndicator {
	return healthIndicators[status];
}

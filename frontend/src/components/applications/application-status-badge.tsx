import { StatusPill } from "@/components/status-pill";
import { healthIndicator, syncIndicator } from "@/lib/application-status";
import type { HealthStatus, SyncState } from "@/lib/applications";

export function SyncStatusBadge({ app }: { app: SyncState }) {
	const { label, tone } = syncIndicator(app);
	return <StatusPill tone={tone}>{label()}</StatusPill>;
}

export function HealthStatusBadge({ status }: { status: HealthStatus }) {
	const { label, tone } = healthIndicator(status);
	return <StatusPill tone={tone}>{label()}</StatusPill>;
}

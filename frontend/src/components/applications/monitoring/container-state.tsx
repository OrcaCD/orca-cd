import { StatusPill } from "@/components/status-pill";
import { useNow } from "@/hooks/use-now";
import type { ContainerInfo } from "@/lib/application-containers";
import { m } from "@/lib/paraglide/messages";
import { formatDuration, formatRelativeTime } from "@/lib/utils";
import type { StatusIndicator, StatusTone } from "@/lib/status-tone";

const stateConfig: Record<string, StatusIndicator> = {
	running: { label: () => m.monitoringStateRunning(), tone: "ok" },
	paused: { label: () => m.monitoringStatePaused(), tone: "warning" },
	restarting: { label: () => m.monitoringStateRestarting(), tone: "warning" },
	exited: { label: () => m.monitoringStateExited(), tone: "error" },
	dead: { label: () => m.monitoringStateDead(), tone: "error" },
	created: { label: () => m.monitoringStateCreated(), tone: "unknown" },
	removing: { label: () => m.monitoringStateRemoving(), tone: "unknown" },
};

export function containerStateTone(state: string): StatusTone {
	return stateConfig[state]?.tone ?? "unknown";
}

export function ContainerStatePill({ container }: { container: ContainerInfo }) {
	const now = useNow();
	const label = stateConfig[container.state]?.label() ?? container.state;

	let detail: string | null = null;
	if (container.state === "running" && container.startedAt) {
		detail = m.monitoringUptime({
			duration: formatDuration(now - new Date(container.startedAt).getTime()),
		});
	} else if (container.state === "exited" && container.finishedAt) {
		detail = formatRelativeTime(container.finishedAt, now);
	}

	return (
		<StatusPill tone={containerStateTone(container.state)}>
			{detail ? `${label} · ${detail}` : label}
		</StatusPill>
	);
}

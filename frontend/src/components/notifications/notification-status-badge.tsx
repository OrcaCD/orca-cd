import { StatusBadge } from "@/components/status-badge";
import type { NotificationStatus } from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import type { StatusIndicator } from "@/lib/status-tone";

const notificationIndicators: Record<NotificationStatus, StatusIndicator> = {
	success: { label: () => m.successAlertTitle(), tone: "ok" },
	error: { label: () => m.statusError(), tone: "error" },
	unknown: { label: () => m.unknown(), tone: "unknown" },
};

export function NotificationStatusBadge({ status }: { status: NotificationStatus }) {
	return <StatusBadge status={notificationIndicators[status]} />;
}

import { MousePointerClickIcon, RefreshCw, WebhookIcon, type LucideIcon } from "lucide-react";
import { m } from "@/lib/paraglide/messages";
import type { RepositorySyncType } from "@/lib/repositories";

const syncTypes: Record<RepositorySyncType, { icon: LucideIcon; label: () => string }> = {
	webhook: { icon: WebhookIcon, label: () => m.webhook() },
	polling: { icon: RefreshCw, label: () => m.repoSyncTypePolling() },
	manual: { icon: MousePointerClickIcon, label: () => m.repoSyncTypeManual() },
};

export function SyncTypeIcon({
	syncType,
	className,
}: {
	syncType: RepositorySyncType;
	className?: string;
}) {
	const Icon = syncTypes[syncType].icon;
	return <Icon className={className} />;
}

export function syncTypeLabel(syncType: RepositorySyncType): string {
	return syncTypes[syncType].label();
}

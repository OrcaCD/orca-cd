import { WebhookIcon } from "lucide-react";
import type { NotificationType } from "@/lib/notifications";

export function notificationTypeLabel(type: NotificationType): string {
	return type.charAt(0).toUpperCase() + type.slice(1);
}

export function NotificationTypeIcon({
	type,
	className,
}: {
	type: NotificationType;
	className: string;
}) {
	if (type === "webhook") {
		return <WebhookIcon className={className} />;
	}
	const file = type === "custom" ? "shoutrrr" : type;
	return (
		<img
			src={`/assets/icons/notifications/${file}.svg`}
			alt={notificationTypeLabel(type)}
			className={className}
		/>
	);
}

import { useState } from "react";
import { mutate } from "swr";
import { Check, Send, WebhookIcon } from "lucide-react";
import { NotificationStatusBadge } from "@/components/notifications/notification-status-badge";
import {
	notificationEventLabels,
	resourceConfigs,
} from "@/components/notifications/subscription-fields";
import UpdateNotificationDialog from "@/components/notifications/update-notification-dialog";
import { RelativeTime } from "@/components/relative-time";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { Switch } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { API_BASE } from "@/lib/api";
import {
	deleteNotification,
	getNotificationResourceEvents,
	getNotificationTypeIconPath,
	notificationResources,
	setNotificationEnabled,
	testNotification,
	type Notification,
	type NotificationResource,
} from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import {
	DeleteResourceItem,
	DetailRow,
	ResourceIdentity,
	ResourceMenu,
} from "@/components/resources/resource-actions";

const selectedScopeLabels: Record<NotificationResource, (count: number) => string> = {
	applications: (count) => m.cardScopeApplications({ count }),
	agents: (count) => m.cardScopeAgents({ count }),
	repositories: (count) => m.cardScopeRepositories({ count }),
};

export function subscriptionScope(notification: Notification, resource: NotificationResource) {
	const config = resourceConfigs[resource];
	return notification[config.allKey]
		? config.all()
		: selectedScopeLabels[resource](notification[config.idsKey].length);
}

export function notificationTypeLabel(notification: Notification) {
	return notification.type.charAt(0).toUpperCase() + notification.type.slice(1);
}

function NotificationDetails({ notification }: { notification: Notification }) {
	return (
		<>
			<dl className="divide-y border-y">
				<DetailRow label={m.cardLastDelivery()}>
					<NotificationStatusBadge status={notification.status} />
				</DetailRow>
				<DetailRow label={m.columnCreatedAt()}>
					<RelativeTime value={notification.createdAt} />
				</DetailRow>
				<DetailRow label={m.columnUpdatedAt()}>
					<RelativeTime value={notification.updatedAt} />
				</DetailRow>
			</dl>
			{notificationResources.map((resource) => {
				const events = getNotificationResourceEvents(resource).filter((event) =>
					notification.events.includes(event),
				);
				if (!events.length) {
					return null;
				}
				return (
					<section key={resource}>
						<h3 className="mb-1.5 font-medium">{subscriptionScope(notification, resource)}</h3>
						<ul className="space-y-1 text-sm text-muted-foreground">
							{events.map((event) => (
								<li className="flex items-center gap-2" key={event}>
									<Check className="size-3.5 shrink-0 text-primary" />
									{notificationEventLabels[event]()}
								</li>
							))}
						</ul>
					</section>
				);
			})}
		</>
	);
}

function notificationDetails(notification: Notification) {
	return {
		description: `${notificationTypeLabel(notification)} · ${notification.enabled ? m.enabled() : m.disabled()}`,
		content: <NotificationDetails notification={notification} />,
	};
}

export function NotificationIdentity({
	notification,
	card = false,
}: {
	notification: Notification;
	card?: boolean;
}) {
	return (
		<ResourceIdentity
			card={card}
			name={notification.name}
			details={notificationDetails(notification)}
			icon={
				notification.type === "webhook" ? (
					<WebhookIcon className="size-5" />
				) : (
					<img
						src={getNotificationTypeIconPath(notification.type)}
						alt={m.notificationProviderAlt()}
						className="size-5"
					/>
				)
			}
			subtitle={card && notificationTypeLabel(notification)}
		/>
	);
}

export function EnabledSwitch({ notification }: { notification: Notification }) {
	const [pending, setPending] = useState<boolean | null>(null);
	const { can } = usePermissions();
	const enabled = pending ?? notification.enabled;

	const handleChange = async (checked: boolean) => {
		setPending(checked);
		try {
			await setNotificationEnabled(notification.id, checked);
			await mutate(`${API_BASE}/notifications`);
			toast.add({ type: "success", title: m.notificationUpdated() });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedSaveNotification(),
			});
		} finally {
			setPending(null);
		}
	};

	if (!can("notification", "update", notification.id)) {
		return <span className="shrink-0">{enabled ? m.enabled() : m.disabled()}</span>;
	}

	return (
		<label className="relative flex shrink-0 cursor-pointer items-center gap-2">
			<span>{enabled ? m.enabled() : m.disabled()}</span>
			<Switch
				size="sm"
				checked={enabled}
				disabled={pending !== null}
				onCheckedChange={(checked) => void handleChange(checked)}
			/>
		</label>
	);
}

export function NotificationActions({ notification }: { notification: Notification }) {
	const { can } = usePermissions();
	const canUpdate = can("notification", "update", notification.id);
	const canDelete = can("notification", "delete", notification.id);

	async function handleDelete() {
		try {
			await deleteNotification(notification.id);
			const identifier = notification.name.trim() || notification.id;
			toast.add({ type: "success", title: m.notificationDeleted({ name: identifier }) });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedDeleteNotification(),
			});
		}
	}

	async function handleTest() {
		try {
			await testNotification(notification.id);
			toast.add({ type: "success", title: m.testNotificationSent() });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedSendTestNotification(),
			});
		}
	}

	return (
		<ResourceMenu name={notification.name} details={notificationDetails(notification)}>
			{canUpdate && (
				<>
					<UpdateNotificationDialog notification={notification} asDropdownItem />
					<DropdownMenuItem onClick={handleTest}>
						<Send />
						{m.sendTest()}
					</DropdownMenuItem>
				</>
			)}
			{canDelete && (
				<DeleteResourceItem
					onConfirm={handleDelete}
					title={m.deleteNotificationTitle()}
					description={m.deleteNotificationDescription({ name: notification.name })}
				/>
			)}
		</ResourceMenu>
	);
}

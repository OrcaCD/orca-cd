import { AppWindow, Check, GitBranch, Minus, Server } from "lucide-react";
import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { NotificationStatusBadge } from "@/components/notifications/notification-status-badge";
import { notificationEventLabels } from "@/components/notifications/subscription-fields";
import {
	EnabledSwitch,
	NotificationIdentity,
	NotificationActions,
	subscriptionScope,
} from "@/components/notifications/notification-actions";
import {
	getNotificationResourceEvents,
	notificationResources,
	type Notification,
	type NotificationResource,
} from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";
import { ResourceCard } from "@/components/resources/resource-card";

const resourceIcons: Record<NotificationResource, typeof AppWindow> = {
	applications: AppWindow,
	agents: Server,
	repositories: GitBranch,
};

// One dot per event of the resource, filled when the notification is subscribed to it.
function SubscriptionRow({
	notification,
	resource,
}: {
	notification: Notification;
	resource: NotificationResource;
}) {
	const Icon = resourceIcons[resource];
	const events = getNotificationResourceEvents(resource);
	const subscribed = events.filter((event) => notification.events.includes(event));
	const scope = subscriptionScope(notification, resource);

	return (
		<li className="flex items-center gap-2.5">
			<Icon className="size-4 shrink-0 text-muted-foreground" />
			<span
				className={cn(
					"min-w-0 flex-1 truncate",
					subscribed.length === 0 && "text-muted-foreground",
				)}
			>
				{scope}
			</span>
			<InfoTooltip>
				<InfoTooltipTrigger
					render={<span />}
					className="relative flex shrink-0 cursor-help items-center gap-1 rounded-sm p-1 outline-none focus-visible:ring-2 focus-visible:ring-ring"
					aria-label={m.cardSubscribedEvents({
						count: subscribed.length,
						total: events.length,
					})}
				>
					<span className="mr-1 text-xs text-muted-foreground tabular-nums">
						{subscribed.length}/{events.length}
					</span>
					{events.map((event) => (
						<span
							key={event}
							className={cn(
								"size-2 rounded-full",
								subscribed.includes(event) ? "bg-primary" : "border border-foreground/25",
							)}
						/>
					))}
				</InfoTooltipTrigger>
				<InfoTooltipContent>
					<ul className="space-y-0.5">
						{events.map((event) => (
							<li
								key={event}
								className={cn(
									"flex items-center gap-1.5",
									!subscribed.includes(event) && "opacity-60",
								)}
							>
								{subscribed.includes(event) ? (
									<Check className="size-3" />
								) : (
									<Minus className="size-3" />
								)}
								{notificationEventLabels[event]()}
							</li>
						))}
					</ul>
				</InfoTooltipContent>
			</InfoTooltip>
		</li>
	);
}

export function NotificationCard({ notification }: { notification: Notification }) {
	return (
		<ResourceCard
			identity={<NotificationIdentity notification={notification} card />}
			actions={<NotificationActions notification={notification} />}
			footer={
				<>
					<div className="flex min-w-0 items-center gap-1.5">
						<span className="truncate">{m.cardLastDelivery()}</span>
						<NotificationStatusBadge status={notification.status} />
					</div>
					<EnabledSwitch notification={notification} />
				</>
			}
		>
			<ul
				className={cn(
					"space-y-2 transition-colors",
					!notification.enabled && "text-muted-foreground",
				)}
			>
				{notificationResources.map((resource) => (
					<SubscriptionRow key={resource} notification={notification} resource={resource} />
				))}
			</ul>
		</ResourceCard>
	);
}

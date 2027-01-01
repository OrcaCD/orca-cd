import { createFileRoute } from "@tanstack/react-router";
import CreateNotificationDialog from "@/components/notifications/create-notification-dialog";
import { NotificationCard } from "@/components/notifications/notification-card";
import { columns } from "@/components/notifications/notification-columns";
import { ResourceListPage } from "@/components/resources/resource-list-page";
import { useNotifications } from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/notifications/")({
	component: NotificationsPage,
	head: () => ({
		meta: [{ title: m.pageNotifications() }],
	}),
});

function NotificationsPage() {
	const list = useNotifications();

	return (
		<ResourceListPage
			kind="notification"
			list={list}
			texts={{
				title: m.pageNotifications(),
				description: m.notificationsPageDescription(),
				create: m.addNotification(),
				searchLabel: m.searchNotificationsLabel(),
				searchPlaceholder: m.searchNotifications(),
				loading: m.loadingNotifications(),
				emptyTitle: m.noNotificationsYet(),
				emptyDescription: m.noNotificationsYetDescription(),
				noMatchesTitle: m.noNotificationsFound(),
				noMatchesDescription: m.noNotificationsFoundDescription(),
				total: (count) => m.totalNotificationsCount({ count }),
			}}
			createDialog={CreateNotificationDialog}
			renderCard={(notification) => (
				<NotificationCard key={notification.id} notification={notification} />
			)}
			columns={columns}
			initialVisibility={{ createdAt: false }}
		/>
	);
}

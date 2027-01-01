import { useDeferredValue, useMemo, useRef, useState } from "react";
import { PageContainer, PageHeader } from "@/components/page-header";
import {
	EmptyState,
	ResourceGrid,
	ResourceGridSkeleton,
	ResourceTableSkeleton,
} from "@/components/resources/collection-states";
import { ResourceToolbar } from "@/components/resource-toolbar";
import { createFileRoute } from "@tanstack/react-router";
import { Bell, Plus } from "lucide-react";

import CreateNotificationDialog from "@/components/notifications/create-notification-dialog";
import { useSharedDialog } from "@/hooks/use-shared-dialog";
import { columns } from "@/components/notifications/notification-columns";
import { ResourceTable } from "@/components/tables/resource-table";
import { Button } from "@/components/ui/button";
import { NotificationCard } from "@/components/notifications/notification-card";
import { useFetch } from "@/lib/api";
import { usePreferredLayout } from "@/lib/layout-preference";
import type { Notification } from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { toSearchableText } from "@/lib/utils";

export const Route = createFileRoute("/_authenticated/notifications/")({
	component: NotificationsPage,
	head: () => ({
		meta: [{ title: m.pageNotifications() }],
	}),
});

function NotificationsPage() {
	const { data, isLoading } = useFetch<Notification[]>("/notifications");
	const [searchQuery, setSearchQuery] = useState("");
	const searchInputRef = useRef<HTMLInputElement>(null);
	// The list replaces the empty state as soon as a notification exists, the dialog has to stay.
	const {
		fallbackRef: addNotificationRef,
		triggerProps: addNotificationTrigger,
		openFrom: openAddNotification,
		dialogProps: addNotificationDialog,
	} = useSharedDialog();
	const { can } = usePermissions();
	const canCreate = can("notification", "create");
	const { preferredLayout: viewMode, setPreferredLayout: setViewMode } = usePreferredLayout();

	const deferredSearchQuery = useDeferredValue(searchQuery);
	const filteredNotifications = useMemo(() => {
		const query = deferredSearchQuery.trim().toLowerCase();
		if (!query) {
			return data ?? [];
		}

		return (
			data?.filter((notification) => {
				return toSearchableText(notification).includes(query);
			}) ?? []
		);
	}, [data, deferredSearchQuery]);

	return (
		<PageContainer>
			<PageHeader
				title={m.pageNotifications()}
				description={m.notificationsPageDescription()}
				actions={
					canCreate && (
						<Button
							{...addNotificationTrigger}
							ref={addNotificationRef}
							onClick={openAddNotification}
						>
							<Plus />
							{m.addNotification()}
						</Button>
					)
				}
			/>
			{canCreate && <CreateNotificationDialog {...addNotificationDialog} />}

			<div className="space-y-4">
				{(data?.length !== 0 || searchQuery.length > 0) && (
					<ResourceToolbar
						viewMode={viewMode}
						setViewMode={setViewMode}
						value={searchQuery}
						onChange={setSearchQuery}
						inputRef={searchInputRef}
						label={m.searchNotificationsLabel()}
						placeholder={m.searchNotifications()}
					/>
				)}

				{isLoading ? (
					viewMode === "grid" ? (
						<ResourceGridSkeleton kind="notification" label={m.loadingNotifications()} />
					) : (
						<ResourceTableSkeleton label={m.loadingNotifications()} />
					)
				) : data?.length === 0 ? (
					<EmptyState
						icon={Bell}
						title={m.noNotificationsYet()}
						description={m.noNotificationsYetDescription()}
						action={
							canCreate && (
								<Button {...addNotificationTrigger} onClick={openAddNotification}>
									<Plus />
									{m.addNotification()}
								</Button>
							)
						}
					/>
				) : filteredNotifications.length === 0 ? (
					<EmptyState
						variant="noMatches"
						title={m.noNotificationsFound()}
						description={m.noNotificationsFoundDescription()}
						action={
							<Button
								variant="outline"
								onClick={() => {
									setSearchQuery("");
									searchInputRef.current?.focus();
								}}
							>
								{m.searchClear()}
							</Button>
						}
					/>
				) : viewMode === "grid" ? (
					<ResourceGrid>
						{filteredNotifications.map((notification) => (
							<NotificationCard key={notification.id} notification={notification} />
						))}
					</ResourceGrid>
				) : (
					<ResourceTable
						columns={columns}
						data={filteredNotifications}
						initialVisibility={{ createdAt: false }}
						total={m.totalNotificationsCount({ count: filteredNotifications.length })}
					/>
				)}
			</div>
		</PageContainer>
	);
}

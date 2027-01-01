import type { LucideIcon } from "lucide-react";
import {
	type Notification,
	type NotificationEvent,
	type NotificationResource,
	subscriptionKeys,
} from "./notifications";
import { m } from "./paraglide/messages";
import { allResourcesLabels, resourceIcons, resourceLabels } from "./permission-labels";

export const notificationEventLabels: Record<NotificationEvent, () => string> = {
	"application.deployment.succeeded": () => m.notificationEventDeploymentSucceeded(),
	"application.deployment.failed": () => m.notificationEventDeploymentFailed(),
	"application.image_update.succeeded": () => m.notificationEventImageUpdateSucceeded(),
	"application.image_update.failed": () => m.notificationEventImageUpdateFailed(),
	"application.sync.failed": () => m.notificationEventSyncFailed(),
	"application.health.unhealthy": () => m.notificationEventHealthUnhealthy(),
	"application.health.recovered": () => m.notificationEventHealthRecovered(),
	"application.rollback.succeeded": () => m.notificationEventRollbackSucceeded(),
	"application.rollback.failed": () => m.notificationEventRollbackFailed(),
	"agent.offline": () => m.notificationEventAgentOffline(),
	"agent.online": () => m.notificationEventAgentOnline(),
	"repository.sync.failed": () => m.notificationEventRepositorySyncFailed(),
	"repository.sync.recovered": () => m.notificationEventRepositorySyncRecovered(),
};

interface ResourceConfig {
	icon: LucideIcon;
	title: () => string;
	all: () => string;
	allDescription: () => string;
	select: () => string;
	selected: (count: number) => string;
	empty: () => string;
}

export const notificationResourceConfigs: Record<NotificationResource, ResourceConfig> = {
	applications: {
		icon: resourceIcons.application,
		title: resourceLabels.application,
		all: allResourcesLabels.application,
		allDescription: () => m.allApplicationsDescription(),
		select: () => m.selectApplications(),
		selected: (count) => m.cardScopeApplications({ count }),
		empty: () => m.noApplicationsAvailable(),
	},
	agents: {
		icon: resourceIcons.agent,
		title: resourceLabels.agent,
		all: allResourcesLabels.agent,
		allDescription: () => m.allAgentsDescription(),
		select: () => m.selectAgents(),
		selected: (count) => m.cardScopeAgents({ count }),
		empty: () => m.noAgentsAvailable(),
	},
	repositories: {
		icon: resourceIcons.repository,
		title: resourceLabels.repository,
		all: allResourcesLabels.repository,
		allDescription: () => m.allRepositoriesDescription(),
		select: () => m.selectRepositories(),
		selected: (count) => m.cardScopeRepositories({ count }),
		empty: () => m.noRepositoriesAvailable(),
	},
};

export function notificationScope(notification: Notification, resource: NotificationResource) {
	const config = notificationResourceConfigs[resource];
	const { all, ids } = subscriptionKeys[resource];
	return notification[all] ? config.all() : config.selected(notification[ids].length);
}

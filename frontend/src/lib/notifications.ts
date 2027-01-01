import { mutate } from "swr";
import { API_BASE, fetcher, useFetch } from "./api";

export type NotificationStatus = "unknown" | "success" | "error";
export const notificationTypes = [
	"discord",
	"gotify",
	"slack",
	"teams",
	"email",
	"webhook",
	"custom",
] as const;
export type NotificationType = (typeof notificationTypes)[number];

export const notificationEvents = [
	"application.deployment.succeeded",
	"application.deployment.failed",
	"application.image_update.succeeded",
	"application.image_update.failed",
	"application.sync.failed",
	"application.health.unhealthy",
	"application.health.recovered",
	"application.rollback.succeeded",
	"application.rollback.failed",
	"agent.offline",
	"agent.online",
	"repository.sync.failed",
	"repository.sync.recovered",
] as const;
export type NotificationEvent = (typeof notificationEvents)[number];

export const notificationResources = ["applications", "agents", "repositories"] as const;
export type NotificationResource = (typeof notificationResources)[number];

const notificationEventPrefixes: Record<NotificationResource, string> = {
	applications: "application.",
	agents: "agent.",
	repositories: "repository.",
};

export function getNotificationResourceEvents(resource: NotificationResource): NotificationEvent[] {
	return notificationEvents.filter((event) =>
		event.startsWith(notificationEventPrefixes[resource]),
	);
}

export interface NotificationSubscription {
	events: NotificationEvent[];
	allApplications: boolean;
	applicationIds: string[];
	allAgents: boolean;
	agentIds: string[];
	allRepositories: boolean;
	repositoryIds: string[];
}

export interface Notification extends NotificationSubscription {
	id: string;
	name: string;
	enabled: boolean;
	status: NotificationStatus;
	type: NotificationType;
	messageTemplates: MessageTemplates;
	createdAt: string;
	updatedAt: string;
}

/** What can be changed after a notification was created. */
export interface NotificationSettings {
	enabled: boolean;
	subscription: NotificationSubscription;
	messageTemplates: MessageTemplates;
}

export type MessageTemplates = Record<NotificationResource, string>;

export const maxMessageTemplateLength = 2000;

export const messageTemplatePlaceholders: Record<NotificationResource, readonly string[]> = {
	applications: ["Message", "Event", "Application", "Commit", "Error", "URL"],
	agents: ["Message", "Event", "Agent", "Error", "URL"],
	repositories: ["Message", "Event", "Repository", "Error", "URL"],
};

export const messageTemplateExample = "{{.Message}}{{if .Error}} <!here>{{end}}";

/** The fields of a subscription that select its resources. */
export const subscriptionKeys = {
	applications: { all: "allApplications", ids: "applicationIds" },
	agents: { all: "allAgents", ids: "agentIds" },
	repositories: { all: "allRepositories", ids: "repositoryIds" },
} as const;

function toSettingsRequest({ enabled, subscription, messageTemplates }: NotificationSettings) {
	const request = { enabled, ...subscription, messageTemplates: { ...messageTemplates } };
	for (const resource of notificationResources) {
		const { all, ids } = subscriptionKeys[resource];
		// The selection is hidden, but kept in the form, while all resources are subscribed.
		if (request[all]) {
			request[ids] = [];
		}
		request.messageTemplates[resource] = messageTemplates[resource].trim();
	}
	return request;
}

export function createNotification({
	name,
	type,
	config,
	...settings
}: NotificationSettings & {
	name: string;
	type: NotificationType;
	config: string;
}): Promise<Notification> {
	return fetcher<Notification>("/notifications", "POST", {
		name,
		type,
		config,
		...toSettingsRequest(settings),
	});
}

export function updateNotification(
	id: string,
	settings: NotificationSettings,
): Promise<Notification> {
	return fetcher<Notification>(`/notifications/${id}`, "PUT", toSettingsRequest(settings));
}

export function setNotificationEnabled(id: string, enabled: boolean): Promise<Notification> {
	return fetcher<Notification>(`/notifications/${id}/enabled`, "PUT", { enabled });
}

export function deleteNotification(id: string): Promise<void> {
	return fetcher(`/notifications/${id}`, "DELETE");
}

export function validateMessageTemplate(
	resource: NotificationResource,
	messageTemplate: string,
): Promise<void> {
	return fetcher("/notifications/validate-template", "POST", {
		resource,
		messageTemplate,
	});
}

/** Sends the default test message, or the message of a template that may not be saved yet. */
export function testNotification(
	id: string,
	template?: { resource: NotificationResource; messageTemplate: string },
): Promise<void> {
	return fetcher(`/notifications/${id}/test`, "POST", template);
}

export function useNotifications() {
	return useFetch<Notification[]>("/notifications");
}

/** Loads the notifications again without waiting for the live update. */
export function refreshNotifications(): Promise<unknown> {
	return mutate(`${API_BASE}/notifications`);
}

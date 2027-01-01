import { m } from "@/lib/paraglide/messages";
import { usePagedFetch } from "./paged-fetch";
import { shortCommit } from "./utils";

export enum ApplicationEventType {
	Deployment = "deployment",
	CommitSync = "commit_sync",
	ImageUpdate = "image_update",
	Rollback = "rollback",
}

export enum ApplicationEventSource {
	Manual = "manual",
	ApplicationCreated = "application_created",
	RepositoryPolling = "repository_polling",
	RepositoryWebhook = "repository_webhook",
	GitHubActions = "github_actions",
	ImagePolling = "image_polling",
	ImageWebhook = "image_webhook",
	AgentReconnect = "agent_reconnect",
	DeploymentFailure = "deployment_failure",
	HealthCheck = "health_check",
}

export enum ApplicationEventStatus {
	Running = "running",
	Succeeded = "succeeded",
	Failed = "failed",
	NoChange = "no_change",
	// An image update the minimum release age held back.
	HeldBack = "held_back",
	// A deployment waiting for an offline agent to reconnect.
	Deferred = "deferred",
}

export enum DeploymentStatus {
	Pending = "pending",
	Verifying = "verifying",
	Succeeded = "succeeded",
}

export interface ApplicationEvent {
	id: string;
	createdAt: string;
	completedAt: string | null;
	type: ApplicationEventType;
	source: ApplicationEventSource;
	status: ApplicationEventStatus;
	actorName: string | null;
	commitHash: string | null;
	commitMessage: string | null;
	errorMessage: string | null;
	deploymentId: string | null;
	deploymentStatus: DeploymentStatus | null;
	// waitingForAgent is set while the health is checked but the agent is offline.
	waitingForAgent?: boolean;
}

const typeLabels: Record<ApplicationEventType, () => string> = {
	[ApplicationEventType.Deployment]: () => m.eventTypeDeployment(),
	[ApplicationEventType.CommitSync]: () => m.eventTypeCommitSync(),
	[ApplicationEventType.ImageUpdate]: () => m.eventTypeImageUpdate(),
	[ApplicationEventType.Rollback]: () => m.eventTypeRollback(),
};

const sourceLabels: Record<ApplicationEventSource, () => string> = {
	[ApplicationEventSource.Manual]: () => m.eventSourceManual(),
	[ApplicationEventSource.ApplicationCreated]: () => m.eventSourceApplicationCreated(),
	[ApplicationEventSource.RepositoryPolling]: () => m.eventSourceRepositoryPolling(),
	[ApplicationEventSource.RepositoryWebhook]: () => m.eventSourceRepositoryWebhook(),
	[ApplicationEventSource.GitHubActions]: () => m.eventSourceGitHubActions(),
	[ApplicationEventSource.ImagePolling]: () => m.eventSourceImagePolling(),
	[ApplicationEventSource.ImageWebhook]: () => m.eventSourceImageWebhook(),
	[ApplicationEventSource.AgentReconnect]: () => m.eventSourceAgentReconnect(),
	[ApplicationEventSource.DeploymentFailure]: () => m.eventSourceDeploymentFailure(),
	[ApplicationEventSource.HealthCheck]: () => m.eventSourceHealthCheck(),
};

function eventTypeLabel(type: ApplicationEventType): string {
	return typeLabels[type]?.() ?? type;
}

export function eventSourceLabel(source: ApplicationEventSource): string {
	return sourceLabels[source]?.() ?? source;
}

function isAutomaticRollback(event: ApplicationEvent): boolean {
	return (
		event.type === ApplicationEventType.Rollback &&
		(event.source === ApplicationEventSource.DeploymentFailure ||
			event.source === ApplicationEventSource.HealthCheck)
	);
}

export function eventTitle(event: ApplicationEvent): string {
	if (event.type !== ApplicationEventType.Rollback) {
		return eventTypeLabel(event.type);
	}
	const commit = shortCommit(event.commitHash ?? "");
	return isAutomaticRollback(event)
		? m.historyAutomaticRollbackTo({ commit })
		: m.historyRollbackTo({ commit });
}

/** Whether the message of an event says why it failed, not why it did nothing or waits. */
export function isEventFailure(event: ApplicationEvent): boolean {
	return (
		event.status !== ApplicationEventStatus.HeldBack &&
		event.status !== ApplicationEventStatus.Deferred
	);
}

export function eventMessageTitle(event: ApplicationEvent): string {
	switch (event.status) {
		case ApplicationEventStatus.HeldBack:
			return m.applicationHistoryHeldBackDetails();
		case ApplicationEventStatus.Deferred:
			return m.applicationHistoryDeferredDetails();
		default:
			return m.applicationHistoryErrorDetails();
	}
}

export type RestorableEvent = ApplicationEvent & { deploymentId: string };

/** Always false while the current deployment is not loaded yet, which is when it is undefined. */
export function canRollBackTo(
	event: ApplicationEvent,
	currentDeploymentId: string | null | undefined,
): event is RestorableEvent {
	return (
		currentDeploymentId !== undefined &&
		event.type !== ApplicationEventType.Rollback &&
		event.deploymentId !== null &&
		event.deploymentStatus === DeploymentStatus.Succeeded &&
		event.deploymentId !== currentDeploymentId
	);
}

export function isCurrentDeployment(event: ApplicationEvent, currentDeploymentId?: string | null) {
	return (
		event.type !== ApplicationEventType.Rollback &&
		event.deploymentId !== null &&
		event.deploymentId === currentDeploymentId
	);
}

/** Loads the events of an application page by page, the newest first. */
export function useApplicationEvents(applicationId: string, search: string) {
	return usePagedFetch<ApplicationEvent>(`/applications/${applicationId}/events`, search);
}

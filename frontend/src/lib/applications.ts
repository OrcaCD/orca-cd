import { AgentStatus } from "./agents";
import { fetcher, useFetch } from "./api";
import type { RepositorySyncType } from "./repositories";
import type { ApplicationEventSource, ApplicationEvent } from "./application-events";

export interface Application {
	id: string;
	icon: string;
	name: string;
	syncStatus: SyncStatus;
	catchUpPending: boolean;
	healthStatus: HealthStatus;
	repositoryId: string;
	repositoryName: string;
	repositoryUrl: string;
	repositorySyncType: RepositorySyncType;
	branch: string;
	commit: string;
	commitMessage: string;
	lastSyncedAt?: string;
	lastSyncError?: string;
	lastSyncSource?: ApplicationEventSource;
	path: string;
	additionalFilePaths: string[];
	agentId: string;
	agentName: string;
	agentStatus: AgentStatus;
	createdAt: string;
	updatedAt: string;
	composeFile: string;
	previousComposeFile?: string;
	imagePollEnabled: boolean;
	imagePollIntervalSeconds: number;
	deleteOldImages: boolean;
	imageWebhookEnabled: boolean;
	imageWebhookUrl?: string;
	currentDeploymentId: string | null;
	rolledBackAt: string | null;
	rolledBackCommit: string | null;
	rolledBackReason: string | null;
	autoSyncPaused: boolean;
	rollback: RollbackSettings;
	warnings: ApplicationWarning[];
	releaseAge: ReleaseAgeSettings;
	autoUpdate: AutoUpdateSettings;
	// managedSettings come from x-orcacd in the compose file and can only be changed there.
	managedSettings: ManagedSetting[];
	// composeSettingsEnabled applies x-orcacd of the compose file to the application.
	composeSettingsEnabled: boolean;
	// composeSettingsDisabledByHub means DISABLE_COMPOSE_SETTINGS turned x-orcacd off for all applications.
	composeSettingsDisabledByHub: boolean;
}

// ManagedSetting is the path of a setting in the application, like "rollback.enabled".
export type ManagedSetting =
	| "icon"
	| "imagePollEnabled"
	| "imagePollIntervalSeconds"
	| "deleteOldImages"
	| "rollback.enabled"
	| "rollback.onDeployFailure"
	| "rollback.onUnhealthy"
	| "rollback.healthTimeoutSeconds"
	| "rollback.pauseAutoSync"
	| "releaseAge.minimumSeconds"
	| "releaseAge.allowedRegistries"
	| `releaseAge.serviceOverrides.${string}`
	| `autoUpdate.services.${string}`;

export function isManaged(application: Application | undefined, setting: ManagedSetting): boolean {
	return application?.managedSettings.includes(setting) ?? false;
}

interface ReleaseAgeSettings {
	// minimumSeconds is how long ago an image has to be pushed before it is updated to.
	// 0 disables it, null uses the global default, which is also the least one.
	minimumSeconds: number | null;
	// allowedRegistries skip the check, in addition to the global ones.
	allowedRegistries: string[];
	// serviceOverrides overrides minimumSeconds per compose service.
	serviceOverrides: Record<string, number>;
	// exemptServices are services an admin let wait less than the global minimum, or not at all.
	exemptServices: string[];
}

export interface AutoUpdateSettings {
	// disabledServices are left as they are by image polling, image pull webhooks and
	// pulls of the whole application. A pull that names one still updates it.
	disabledServices: string[];
}

interface RollbackSettings {
	enabled: boolean;
	onDeployFailure: boolean;
	onUnhealthy: boolean;
	healthTimeoutSeconds: number;
	pauseAutoSync: boolean;
}

export interface ApplicationWarning {
	code:
		| "invalid_compose"
		| "missing_restart_policy"
		| "database_without_volume"
		| "privileged_container"
		| "host_network"
		| "host_namespace"
		| "unsupported_compose_feature";
	service?: string;
	field?: string;
}

export interface ApplicationListItem {
	id: string;
	name: string;
	icon: string;
	syncStatus: SyncStatus;
	catchUpPending: boolean;
	healthStatus: HealthStatus;
	repositoryId: string;
	repositoryName: string;
	agentId: string;
	agentName: string;
	agentStatus: AgentStatus;
	branch: string;
	commit: string;
	lastSyncedAt?: string;
	lastSyncError?: string;
	path: string;
	rolledBackAt: string | null;
	rolledBackCommit: string | null;
}

interface ApplicationActivityDay {
	date: string;
	succeeded: number;
	failed: number;
}

export interface ApplicationActivityDeployment extends ApplicationEvent {
	applicationId: string;
	applicationName: string;
	applicationIcon: string;
}

export interface ApplicationActivity {
	days: ApplicationActivityDay[];
	recentDeployments: ApplicationActivityDeployment[];
}

export enum SyncStatus {
	Synced = "synced",
	OutOfSync = "out_of_sync",
	Syncing = "syncing",
	Unknown = "unknown",
}

export type CatchUpState = "waiting_for_reconnect" | "queued";

export type SyncState = Pick<
	Application,
	"syncStatus" | "catchUpPending" | "agentStatus" | "lastSyncError"
>;

/**
 * Whether a new revision waits for the agent to reconnect or to deploy it. Applications with a sync
 * error have none, so their status matches the error alert.
 */
export function getCatchUpState(app: SyncState): CatchUpState | null {
	if (!app.catchUpPending || app.syncStatus === SyncStatus.Syncing || app.lastSyncError) {
		return null;
	}
	if (app.agentStatus === AgentStatus.Offline) {
		return "waiting_for_reconnect";
	}
	return "queued";
}

export enum HealthStatus {
	Healthy = "healthy",
	Unhealthy = "unhealthy",
	Stopped = "stopped",
	Degraded = "degraded",
	Unknown = "unknown",
}

interface CreateApplicationRequest {
	name: string;
	icon: string;
	repositoryId: string;
	agentId: string;
	branch: string;
	path: string;
	additionalFilePaths?: string[];
	imagePollEnabled: boolean;
	imagePollIntervalSeconds: number;
	deleteOldImages: boolean;
	composeSettingsEnabled?: boolean;
}

interface UpdateApplicationRequest {
	name: string;
	icon: string;
	repositoryId: string;
	agentId: string;
	branch: string;
	path: string;
	additionalFilePaths?: string[];
	imagePollEnabled: boolean;
	imagePollIntervalSeconds: number;
	deleteOldImages: boolean;
	composeSettingsEnabled?: boolean;
}

interface DeployApplicationResponse {
	message: string;
}

export function createApplication(data: CreateApplicationRequest): Promise<Application> {
	return fetcher<Application>("/applications", "POST", data);
}

export function updateApplication(
	id: string,
	data: UpdateApplicationRequest,
): Promise<Application> {
	return fetcher<Application>(`/applications/${id}`, "PUT", data);
}

const updateRequestSettings = [
	"icon",
	"imagePollEnabled",
	"imagePollIntervalSeconds",
	"deleteOldImages",
] as const;

// withManagedValues sends the current values of the settings that x-orcacd
// manages, which a sync may have changed after the form was opened.
export function withManagedValues(
	application: Application,
	data: UpdateApplicationRequest,
): UpdateApplicationRequest {
	const result = { ...data };
	for (const setting of updateRequestSettings) {
		if (isManaged(application, setting)) {
			Object.assign(result, { [setting]: application[setting] });
		}
	}
	return result;
}

export function deleteApplication(id: string): Promise<void> {
	return fetcher(`/applications/${id}`, "DELETE");
}

export function deployApplication(id: string): Promise<DeployApplicationResponse> {
	return fetcher<DeployApplicationResponse>(`/applications/${id}/deploy`, "POST");
}

export function pullApplicationImages(id: string): Promise<DeployApplicationResponse> {
	return fetcher<DeployApplicationResponse>(`/applications/${id}/pull-images`, "POST");
}

export type ServiceAction = "start" | "restart" | "stop";

export function runServiceAction(
	id: string,
	action: ServiceAction,
	services: string[],
): Promise<{ message: string }> {
	return fetcher<{ message: string }>(`/applications/${id}/services/${action}`, "POST", {
		services,
	});
}

interface GenerateImageWebhookResponse {
	secret: string;
	webhookUrl: string;
}

export function generateImageWebhook(id: string): Promise<GenerateImageWebhookResponse> {
	return fetcher<GenerateImageWebhookResponse>(`/applications/${id}/image-webhook`, "POST");
}

export function revokeImageWebhook(id: string): Promise<void> {
	return fetcher(`/applications/${id}/image-webhook`, "DELETE");
}

export function rollbackApplication(
	id: string,
	deploymentId: string,
): Promise<DeployApplicationResponse> {
	return fetcher<DeployApplicationResponse>(
		`/applications/${id}/deployments/${deploymentId}/rollback`,
		"POST",
	);
}

export function resumeApplicationAutoSync(id: string): Promise<DeployApplicationResponse> {
	return fetcher<DeployApplicationResponse>(`/applications/${id}/resume-auto-sync`, "POST");
}

export function updateRollbackSettings(id: string, data: RollbackSettings): Promise<Application> {
	return fetcher<Application>(`/applications/${id}/rollback/settings`, "PUT", data);
}

// updateServiceReleaseAge overrides the minimum release age of one compose service, null removes the override.
export function updateServiceReleaseAge(
	id: string,
	service: string,
	minimumSeconds: number | null,
): Promise<Application> {
	return fetcher<Application>(
		`/applications/${id}/release-age/services/${encodeURIComponent(service)}`,
		"PUT",
		{ minimumSeconds },
	);
}

export function updateServiceAutoUpdate(
	id: string,
	service: string,
	enabled: boolean,
): Promise<Application> {
	return fetcher<Application>(
		`/applications/${id}/auto-update/services/${encodeURIComponent(service)}`,
		"PUT",
		{ enabled },
	);
}

export function useApplications() {
	return useFetch<ApplicationListItem[]>("/applications");
}

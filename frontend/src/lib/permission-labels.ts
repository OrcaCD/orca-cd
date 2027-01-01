import { Bell, Container, GitBranch, KeyRound, Server, type LucideIcon } from "lucide-react";
import { m } from "./paraglide/messages";
import type { PermissionAction, PermissionResource } from "./roles";

export const resourceIcons: Record<PermissionResource, LucideIcon> = {
	application: Container,
	repository: GitBranch,
	agent: Server,
	notification: Bell,
	api_token: KeyRound,
};

export const resourceLabels: Record<PermissionResource, () => string> = {
	application: () => m.navApplications(),
	repository: () => m.navRepositories(),
	agent: () => m.navAgents(),
	notification: () => m.navNotifications(),
	api_token: () => m.apiTokens(),
};

export const allResourcesLabels: Record<PermissionResource, () => string> = {
	application: () => m.allApplications(),
	repository: () => m.allRepositories(),
	agent: () => m.allAgents(),
	notification: () => m.allNotifications(),
	api_token: () => m.ownApiTokens(),
};

export const actionLabels: Record<PermissionAction, () => string> = {
	read: () => m.permissionRead(),
	create: () => m.permissionCreate(),
	update: () => m.permissionUpdate(),
	delete: () => m.permissionDelete(),
	deploy: () => m.permissionDeploy(),
	pull_images: () => m.permissionPullImages(),
	rollback: () => m.permissionRollback(),
	sync: () => m.permissionSync(),
	inspect: () => m.permissionInspect(),
	upgrade: () => m.permissionUpgrade(),
};

// Actions that say it all with their label have none.
const actionDescriptions: Record<
	PermissionResource,
	Partial<Record<PermissionAction, () => string>>
> = {
	application: {
		update: () => m.permissionApplicationUpdateDescription(),
		deploy: () => m.permissionApplicationDeployDescription(),
		pull_images: () => m.permissionApplicationPullImagesDescription(),
		rollback: () => m.permissionApplicationRollbackDescription(),
		delete: () => m.permissionApplicationDeleteDescription(),
		inspect: () => m.permissionApplicationInspectDescription(),
	},
	repository: {
		update: () => m.permissionRepositoryUpdateDescription(),
		sync: () => m.permissionRepositorySyncDescription(),
		delete: () => m.permissionRepositoryDeleteDescription(),
	},
	agent: {
		update: () => m.permissionAgentUpdateDescription(),
		delete: () => m.permissionAgentDeleteDescription(),
		inspect: () => m.permissionAgentInspectDescription(),
		upgrade: () => m.permissionAgentUpgradeDescription(),
	},
	notification: {
		update: () => m.permissionNotificationUpdateDescription(),
	},
	api_token: {
		create: () => m.permissionApiTokenCreateDescription(),
	},
};

export function actionDescription(
	resource: PermissionResource,
	action: PermissionAction,
): string | undefined {
	return actionDescriptions[resource][action]?.();
}

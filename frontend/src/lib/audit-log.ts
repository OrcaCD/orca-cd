import { m } from "@/lib/paraglide/messages";
import { roleName, type RoleBuiltIn } from "./roles";
import type { UserDetail } from "./users";

export interface AuditLog {
	id: string;
	createdAt: string;
	user: UserDetail | null;
	eventType: EventType | (string & {});
	targetType: TargetType | (string & {});
	targetId: string | null;
	targetName?: string | null;
	targetIcon?: string | null;
	targetBuiltIn?: RoleBuiltIn | null;
	targetDeleted?: boolean;
	apiTokenId: string | null;
	apiTokenName?: string | null;
}

export interface AuditLogsPage {
	items: AuditLog[];
	hasMore: boolean;
}

export enum TargetType {
	Agent = "agent",
	Application = "application",
	Repository = "repository",
	User = "user",
	OidcProvider = "oidc-provider",
	Role = "role",
	ApiToken = "api-token",
	Passkey = "passkey",
	Settings = "settings",
}

enum EventType {
	Created = "created",
	Updated = "updated",
	Deleted = "deleted",
	RotatedToken = "rotated-token",
	EnabledImageWebhook = "enabled-image-webhook",
	DisabledImageWebhook = "disabled-image-webhook",
	RevokedSessions = "revoked-sessions",
	UpdatedEnvironment = "updated-environment",
	RolesUpdated = "roles-updated",
	RolesSynced = "roles-synced",
	MembersUpdated = "members-updated",
	RevokedApiToken = "revoked-api-token",
	FirstUsedApiToken = "first-used-api-token",
	PasskeyAdded = "passkey-added",
	PasskeyDeleted = "passkey-deleted",
	RolledBack = "rolled-back",
	ResumedAutoSync = "resumed-auto-sync",
	UpgradeRequested = "upgrade-requested",
	StartedServices = "started-services",
	RestartedServices = "restarted-services",
	StoppedServices = "stopped-services",
	RequestedServicesStart = "requested-services-start",
	RequestedServicesRestart = "requested-services-restart",
	RequestedServicesStop = "requested-services-stop",
}

export function auditEventLabel(eventType: string, targetType: string): string {
	switch (eventType) {
		case EventType.Created:
			switch (targetType) {
				case TargetType.Application:
					return m.auditEventApplicationCreated();
				case TargetType.Agent:
					return m.auditEventAgentCreated();
				case TargetType.Repository:
					return m.auditEventRepositoryCreated();
				case TargetType.User:
					return m.auditEventUserCreated();
				case TargetType.OidcProvider:
					return m.auditEventOidcProviderCreated();
				case TargetType.Role:
					return m.auditEventRoleCreated();
				case TargetType.ApiToken:
					return m.auditEventApiTokenCreated();
				default:
					return m.auditEventCreated();
			}
		case EventType.Updated:
			switch (targetType) {
				case TargetType.Application:
					return m.auditEventApplicationUpdated();
				case TargetType.Agent:
					return m.auditEventAgentUpdated();
				case TargetType.Repository:
					return m.auditEventRepositoryUpdated();
				case TargetType.User:
					return m.auditEventUserUpdated();
				case TargetType.OidcProvider:
					return m.auditEventOidcProviderUpdated();
				case TargetType.Role:
					return m.auditEventRoleUpdated();
				case TargetType.Settings:
					return m.auditEventSettingsUpdated();
				default:
					return m.auditEventUpdated();
			}
		case EventType.Deleted:
			switch (targetType) {
				case TargetType.Application:
					return m.auditEventApplicationDeleted();
				case TargetType.Agent:
					return m.auditEventAgentDeleted();
				case TargetType.Repository:
					return m.auditEventRepositoryDeleted();
				case TargetType.User:
					return m.auditEventUserDeleted();
				case TargetType.OidcProvider:
					return m.auditEventOidcProviderDeleted();
				case TargetType.Role:
					return m.auditEventRoleDeleted();
				default:
					return m.auditEventDeleted();
			}
		case EventType.RotatedToken:
			return m.auditEventRotatedToken();
		case EventType.EnabledImageWebhook:
			return m.auditEventEnabledImageWebhook();
		case EventType.DisabledImageWebhook:
			return m.auditEventDisabledImageWebhook();
		case EventType.RevokedSessions:
			return m.auditEventRevokedSessions();
		case EventType.UpdatedEnvironment:
			return m.auditEventUpdatedEnvironment();
		case EventType.RolesUpdated:
			return m.auditEventRolesUpdated();
		case EventType.RolesSynced:
			return m.auditEventRolesSynced();
		case EventType.MembersUpdated:
			return m.auditEventMembersUpdated();
		case EventType.RevokedApiToken:
			return m.auditEventRevokedApiToken();
		case EventType.FirstUsedApiToken:
			return m.auditEventFirstUsedApiToken();
		case EventType.PasskeyAdded:
			return m.auditEventPasskeyAdded();
		case EventType.PasskeyDeleted:
			return m.auditEventPasskeyDeleted();
		case EventType.RolledBack:
			return m.auditEventRolledBack();
		case EventType.ResumedAutoSync:
			return m.auditEventResumedAutoSync();
		case EventType.UpgradeRequested:
			return m.auditEventAgentUpgradeRequested();
		case EventType.StartedServices:
			return m.auditEventServicesStarted();
		case EventType.RestartedServices:
			return m.auditEventServicesRestarted();
		case EventType.StoppedServices:
			return m.auditEventServicesStopped();
		case EventType.RequestedServicesStart:
			return m.auditEventServicesStartRequested();
		case EventType.RequestedServicesRestart:
			return m.auditEventServicesRestartRequested();
		case EventType.RequestedServicesStop:
			return m.auditEventServicesStopRequested();
		default:
			return eventType;
	}
}

export function auditTargetTypeLabel(targetType: string): string {
	switch (targetType) {
		case TargetType.Application:
			return m.auditTargetApplication();
		case TargetType.Agent:
			return m.auditTargetAgent();
		case TargetType.Repository:
			return m.auditTargetRepository();
		case TargetType.User:
			return m.auditTargetUser();
		case TargetType.OidcProvider:
			return m.auditTargetOidcProvider();
		case TargetType.Role:
			return m.auditTargetRole();
		case TargetType.ApiToken:
			return m.auditTargetApiToken();
		case TargetType.Passkey:
			return m.auditTargetPasskey();
		case TargetType.Settings:
			return m.auditTargetSettings();
		default:
			return targetType;
	}
}

export function auditTargetDisplayName(log: AuditLog): string | null {
	if (log.targetType === TargetType.Role && log.targetBuiltIn) {
		return roleName({ name: log.targetName ?? "", builtIn: log.targetBuiltIn });
	}
	if (log.targetName) {
		return log.targetName;
	}
	if (log.targetType === TargetType.Settings && log.targetId === "release-age") {
		return m.adminReleaseAge();
	}
	return null;
}

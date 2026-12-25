import { m } from "@/lib/paraglide/messages";
import { roleName, type RoleBuiltIn } from "./roles";
import type { UserDetail } from "./users";
import { usePagedFetch } from "./paged-fetch";

export interface AuditLog {
	id: string;
	createdAt: string;
	user: UserDetail | null;
	eventType: string;
	targetType: string;
	targetId: string | null;
	targetName?: string | null;
	targetIcon?: string | null;
	targetBuiltIn?: RoleBuiltIn | null;
	targetDeleted?: boolean;
	apiTokenId: string | null;
	apiTokenName?: string | null;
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

/** What happened to targets of any type. */
const eventLabels: Record<string, () => string> = {
	created: () => m.auditEventCreated(),
	updated: () => m.auditEventUpdated(),
	deleted: () => m.auditEventDeleted(),
	"rotated-token": () => m.auditEventRotatedToken(),
	"enabled-image-webhook": () => m.auditEventEnabledImageWebhook(),
	"disabled-image-webhook": () => m.auditEventDisabledImageWebhook(),
	"revoked-sessions": () => m.auditEventRevokedSessions(),
	"updated-environment": () => m.auditEventUpdatedEnvironment(),
	"roles-updated": () => m.auditEventRolesUpdated(),
	"roles-synced": () => m.auditEventRolesSynced(),
	"members-updated": () => m.auditEventMembersUpdated(),
	"revoked-api-token": () => m.auditEventRevokedApiToken(),
	"first-used-api-token": () => m.auditEventFirstUsedApiToken(),
	"passkey-added": () => m.auditEventPasskeyAdded(),
	"passkey-deleted": () => m.auditEventPasskeyDeleted(),
	"rolled-back": () => m.auditEventRolledBack(),
	"resumed-auto-sync": () => m.auditEventResumedAutoSync(),
	"upgrade-requested": () => m.auditEventAgentUpgradeRequested(),
	"started-services": () => m.auditEventServicesStarted(),
	"restarted-services": () => m.auditEventServicesRestarted(),
	"stopped-services": () => m.auditEventServicesStopped(),
	"requested-services-start": () => m.auditEventServicesStartRequested(),
	"requested-services-restart": () => m.auditEventServicesRestartRequested(),
	"requested-services-stop": () => m.auditEventServicesStopRequested(),
};

/** The same, but naming the type of the target. */
const targetEventLabels: Record<string, Partial<Record<TargetType, () => string>>> = {
	created: {
		[TargetType.Application]: () => m.auditEventApplicationCreated(),
		[TargetType.Agent]: () => m.auditEventAgentCreated(),
		[TargetType.Repository]: () => m.auditEventRepositoryCreated(),
		[TargetType.User]: () => m.auditEventUserCreated(),
		[TargetType.OidcProvider]: () => m.auditEventOidcProviderCreated(),
		[TargetType.Role]: () => m.auditEventRoleCreated(),
		[TargetType.ApiToken]: () => m.auditEventApiTokenCreated(),
	},
	updated: {
		[TargetType.Application]: () => m.auditEventApplicationUpdated(),
		[TargetType.Agent]: () => m.auditEventAgentUpdated(),
		[TargetType.Repository]: () => m.auditEventRepositoryUpdated(),
		[TargetType.User]: () => m.auditEventUserUpdated(),
		[TargetType.OidcProvider]: () => m.auditEventOidcProviderUpdated(),
		[TargetType.Role]: () => m.auditEventRoleUpdated(),
		[TargetType.Settings]: () => m.auditEventSettingsUpdated(),
	},
	deleted: {
		[TargetType.Application]: () => m.auditEventApplicationDeleted(),
		[TargetType.Agent]: () => m.auditEventAgentDeleted(),
		[TargetType.Repository]: () => m.auditEventRepositoryDeleted(),
		[TargetType.User]: () => m.auditEventUserDeleted(),
		[TargetType.OidcProvider]: () => m.auditEventOidcProviderDeleted(),
		[TargetType.Role]: () => m.auditEventRoleDeleted(),
	},
};

/** The hub may already log events this version of the UI doesn't know. */
export function auditEventLabel(eventType: string, targetType: string): string {
	const label = targetEventLabels[eventType]?.[targetType as TargetType] ?? eventLabels[eventType];
	return label?.() ?? eventType;
}

const targetTypeLabels: Record<TargetType, () => string> = {
	[TargetType.Application]: () => m.auditTargetApplication(),
	[TargetType.Agent]: () => m.auditTargetAgent(),
	[TargetType.Repository]: () => m.auditTargetRepository(),
	[TargetType.User]: () => m.auditTargetUser(),
	[TargetType.OidcProvider]: () => m.auditTargetOidcProvider(),
	[TargetType.Role]: () => m.auditTargetRole(),
	[TargetType.ApiToken]: () => m.auditTargetApiToken(),
	[TargetType.Passkey]: () => m.auditTargetPasskey(),
	[TargetType.Settings]: () => m.auditTargetSettings(),
};

export function auditTargetTypeLabel(targetType: string): string {
	return targetTypeLabels[targetType as TargetType]?.() ?? targetType;
}

/** The release age settings are the only ones that are logged by name. */
export function isReleaseAgeSettings(log: AuditLog): boolean {
	return log.targetType === TargetType.Settings && log.targetId === "release-age";
}

export function auditTargetDisplayName(log: AuditLog): string | null {
	if (log.targetType === TargetType.Role && log.targetBuiltIn) {
		return roleName({ name: log.targetName ?? "", builtIn: log.targetBuiltIn });
	}
	if (log.targetName) {
		return log.targetName;
	}
	if (isReleaseAgeSettings(log)) {
		return m.adminReleaseAge();
	}
	return null;
}

/** Loads the audit log page by page, the newest first. */
export function useAuditLogs(search: string) {
	return usePagedFetch<AuditLog>("/admin/audit-logs", search);
}

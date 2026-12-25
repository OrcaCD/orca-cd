import { fetcher, useFetch } from "./api";
import { m } from "@/lib/paraglide/messages";

export type RoleBuiltIn = "admin" | "user";

type UserRoleSource = "manual" | "oidc";

// Mirrors models.PermissionActions in the hub
const permissions = {
	application: [
		"read",
		"create",
		"update",
		"delete",
		"deploy",
		"pull_images",
		"rollback",
		"inspect",
	],
	repository: ["read", "create", "update", "delete", "sync"],
	agent: ["read", "create", "update", "delete", "inspect", "upgrade"],
	notification: ["read", "create", "update", "delete"],
	api_token: ["create"],
} as const;

export type PermissionResource = keyof typeof permissions;
export type PermissionAction = (typeof permissions)[PermissionResource][number];

export const permissionResources = Object.keys(permissions) as PermissionResource[];
export const permissionActions: Record<PermissionResource, readonly PermissionAction[]> =
	permissions;

// Resources that are only granted as a whole, not on single items, like
// creating API tokens.
export const resourcesWithoutItems: PermissionResource[] = ["api_token"];

export interface RolePermission {
	resource: PermissionResource;
	action: PermissionAction;
	resourceId: string | null;
}

export interface RoleMember {
	id: string;
	name: string;
	email: string;
	sources: UserRoleSource[];
}

export interface Role {
	id: string;
	name: string;
	description: string;
	builtIn: RoleBuiltIn | null;
	// Users in any of these groups at their OIDC provider get the role
	oidcGroups: RoleOIDCGroup[];
	permissions: RolePermission[];
	members: RoleMember[];
	createdAt: string;
	updatedAt: string;
}

export interface UserRole {
	id: string;
	name: string;
	builtIn: RoleBuiltIn | null;
	sources: UserRoleSource[];
}

export interface UpsertRoleRequest {
	name: string;
	description: string;
	permissions: RolePermission[];
	userIds: string[];
	oidcGroups: RoleOIDCGroup[];
}

// Group names are only unique within their provider
export interface RoleOIDCGroup {
	providerId: string;
	group: string;
}

// The names of the built-in roles are translated instead of using the stored ones.
export function roleName(role: { name: string; builtIn: RoleBuiltIn | null }): string {
	switch (role.builtIn) {
		case "admin":
			return m.roleAdmin();
		case "user":
			return m.roleUser();
		default:
			return role.name;
	}
}

export function roleDescription(role: {
	description: string;
	builtIn: RoleBuiltIn | null;
}): string {
	switch (role.builtIn) {
		case "admin":
			return m.roleAdminDescription();
		case "user":
			return m.roleUserDescription();
		default:
			return role.description;
	}
}

export function createRole(data: UpsertRoleRequest): Promise<Role> {
	return fetcher<Role>("/admin/roles", "POST", data);
}

export function updateRole(id: string, data: UpsertRoleRequest): Promise<Role> {
	return fetcher<Role>(`/admin/roles/${id}`, "PUT", data);
}

export async function deleteRole(id: string): Promise<void> {
	await fetcher(`/admin/roles/${id}`, "DELETE");
}

export function useRoles() {
	return useFetch<Role[]>("/admin/roles");
}

import { fetcher, useFetch } from "./api";
import type { UserRole } from "./roles";

export interface UserDetail {
	id: string;
	name: string;
	email: string;
	roles: UserRole[];
	providers: string[];
	isLocal: boolean;
	createdAt: string;
	updatedAt: string;
}

interface UserWithEnrollment extends UserDetail {
	/** Only set when the user has to register a new passkey. */
	enrollmentToken?: string;
}

interface UserRequest {
	name: string;
	email: string;
	roleIds: string[];
}

export function createUser(data: UserRequest): Promise<UserWithEnrollment> {
	return fetcher<UserWithEnrollment>("/admin/users", "POST", data);
}

export function updateUser(
	id: string,
	data: UserRequest & { resetPasskeys: boolean },
): Promise<UserWithEnrollment> {
	return fetcher<UserWithEnrollment>(`/admin/users/${id}`, "PUT", data);
}

export async function deleteUser(id: string): Promise<void> {
	await fetcher(`/admin/users/${id}`, "DELETE");
}

export function useUsers() {
	return useFetch<UserDetail[]>("/admin/users");
}

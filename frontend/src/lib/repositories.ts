import { fetcher, useFetch } from "./api";

export type RepositoryProvider =
	| "github"
	| "gitlab"
	| "generic"
	| "bitbucket"
	| "azure_devops"
	| "gitea";

type RepositoryAuthMethod = "none" | "token" | "basic" | "ssh";
export type RepositorySyncType = "polling" | "webhook" | "manual";
export type RepositorySyncStatus = "unknown" | "syncing" | "failed" | "success";

export interface CommitSigningKey {
	type: "pgp" | "ssh";
	fingerprint: string;
	identity: string;
	key: string;
}

export interface Repository {
	id: string;
	name: string;
	url: string;
	provider: RepositoryProvider;
	authMethod: RepositoryAuthMethod;
	syncType: RepositorySyncType;
	syncStatus: RepositorySyncStatus;
	lastSyncError: string | null;
	pollingIntervalSeconds: number | null;
	lastSyncedAt: string | null;
	createdBy: string;
	createdAt: string;
	updatedAt: string;
	appCount: number;
	webhookSecret?: string | undefined;
	webhookUrl?: string | undefined;
	githubActionsOIDCEnabled: boolean;
	githubActionsOIDCAllowRepoSync: boolean;
	githubActionsOIDCAllowImageSync: boolean;
	githubActionsOIDCAllowedBranches: string[];
	githubActionsOIDCAllowedWorkflows: string[];
	commitSigningSupported: boolean;
	requireSignedCommits: boolean;
	/** Only returned for a single repository, not by the list */
	commitSigningKeys?: CommitSigningKey[];
}

interface CreateRepositoryRequest {
	url: string;
	provider: RepositoryProvider;
	authMethod: RepositoryAuthMethod;
	authUser?: string;
	authToken?: string;
	syncType: RepositorySyncType;
	pollingIntervalSeconds?: number;
	webhookSecret?: string;
}

interface UpdateRepositoryRequest {
	authMethod?: RepositoryAuthMethod;
	authUser?: string;
	authToken?: string;
	syncType?: RepositorySyncType;
	pollingIntervalSeconds?: number;
	webhookSecret?: string;
	githubActionsOIDCEnabled?: boolean;
	githubActionsOIDCAllowRepoSync?: boolean;
	githubActionsOIDCAllowImageSync?: boolean;
	githubActionsOIDCAllowedBranches?: string[];
	githubActionsOIDCAllowedWorkflows?: string[];
	requireSignedCommits?: boolean;
	commitSigningKeys?: string[];
}

interface TestConnectionRequest {
	url: string;
	provider: RepositoryProvider;
	authMethod: RepositoryAuthMethod;
	authUser?: string;
	authToken?: string;
}

export function createRepository(data: CreateRepositoryRequest): Promise<Repository> {
	return fetcher<Repository>("/repositories", "POST", data);
}

export function testRepositoryConnection(data: TestConnectionRequest): Promise<void> {
	return fetcher("/repositories/test-connection", "POST", data);
}

export function deleteRepository(id: string): Promise<void> {
	return fetcher(`/repositories/${id}`, "DELETE");
}

export function updateRepository(id: string, data: UpdateRepositoryRequest): Promise<Repository> {
	return fetcher<Repository>(`/repositories/${id}`, "PUT", data);
}

export function syncRepository(id: string): Promise<void> {
	return fetcher(`/repositories/${id}/sync`, "POST");
}

export function useRepositories({ enabled = true }: { enabled?: boolean } = {}) {
	return useFetch<Repository[]>(enabled ? "/repositories" : null);
}

export function getGitProviderIconPath(provider: RepositoryProvider): string {
	const iconName = provider === "generic" ? "git" : provider;

	return `/assets/icons/repositories/${iconName}.svg`;
}

export function getGitProviderIconClass(provider: RepositoryProvider): string {
	return provider === "github" ? "dark:invert" : "";
}

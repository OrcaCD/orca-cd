import { fetcher, useFetch } from "./api";
import { m } from "./paraglide/messages";
import type { StatusIndicator } from "./status-tone";

export const repositoryProviders = [
	"github",
	"gitlab",
	"gitea",
	"azure_devops",
	"bitbucket",
	"generic",
] as const;
export type RepositoryProvider = (typeof repositoryProviders)[number];

export const repositorySyncTypes = ["webhook", "polling", "manual"] as const;
export type RepositorySyncType = (typeof repositorySyncTypes)[number];

type RepositoryAuthMethod = "none" | "token" | "basic" | "ssh";
export type RepositorySyncStatus = "unknown" | "syncing" | "failed" | "success";

export const repositorySyncIndicators: Record<RepositorySyncStatus, StatusIndicator> = {
	success: { label: () => m.repoSyncStatusSuccess(), tone: "ok" },
	syncing: { label: () => m.repoSyncStatusSyncing(), tone: "progress" },
	failed: { label: () => m.repoSyncStatusFailed(), tone: "error" },
	unknown: { label: () => m.unknown(), tone: "unknown" },
};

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

export interface RepositoryTreeEntry {
	path: string;
	type: "file" | "dir";
}

interface RepositoryAuth {
	authMethod: RepositoryAuthMethod;
	authToken?: string;
}

/** The hub also supports other methods, but the UI only offers a token. */
export function tokenAuth(authToken: string): RepositoryAuth {
	const token = authToken.trim();
	return token ? { authMethod: "token", authToken: token } : { authMethod: "none" };
}

interface TestConnectionRequest extends RepositoryAuth {
	url: string;
	provider: RepositoryProvider;
}

interface CreateRepositoryRequest extends TestConnectionRequest {
	syncType: RepositorySyncType;
}

interface UpdateRepositoryRequest extends Partial<RepositoryAuth> {
	syncType?: RepositorySyncType;
	pollingIntervalSeconds?: number;
	githubActionsOIDCEnabled?: boolean;
	githubActionsOIDCAllowRepoSync?: boolean;
	githubActionsOIDCAllowImageSync?: boolean;
	githubActionsOIDCAllowedBranches?: string[];
	githubActionsOIDCAllowedWorkflows?: string[];
	requireSignedCommits?: boolean;
	commitSigningKeys?: string[];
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

export function useRepository(id: string | null) {
	return useFetch<Repository>(id === null ? null : `/repositories/${id}`);
}

/** Loads nothing without an ID. */
export function useRepositoryBranches(id: string) {
	return useFetch<string[]>(id && `/repositories/${id}/branches`);
}

/** Loads the files of a branch, or nothing without an ID or branch. */
export function useRepositoryTree(id: string, branch: string) {
	return useFetch<RepositoryTreeEntry[]>(
		id && branch && `/repositories/${id}/tree?branch=${encodeURIComponent(branch)}`,
	);
}

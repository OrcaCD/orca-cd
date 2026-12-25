import { fetcher, useFetch } from "./api";

const AGENT_LOGS_CAPABILITY = "agent-logs";

export enum AgentStatus {
	Offline = "offline",
	Online = "online",
	Error = "error",
}

export enum AgentVersionStatus {
	UpToDate = "upToDate",
	Outdated = "outdated",
	Incompatible = "incompatible",
	Unknown = "unknown",
}

export type AgentUpdateState = "pending" | "pulling" | "replacing" | "succeeded" | "failed";

export type AgentUpdateManualReason =
	| "pinned"
	| "tag_not_covered"
	| "unsupported"
	| "not_compose"
	| "disabled"
	| "agent_too_old";

export interface AgentUpdate {
	imageRef: string | null;
	availableVersion: string | null;
	manualReason: AgentUpdateManualReason | null;
	state: AgentUpdateState | null;
	targetVersion: string | null;
	error: string | null;
	log: string | null;
	startedAt: string | null;
	finishedAt: string | null;
}

export interface Agent {
	id: string;
	icon: string;
	name: string;
	status: AgentStatus;
	appsCount?: number;
	lastSeen?: string;
	version?: string | null;
	dockerVersion?: string | null;
	versionStatus: AgentVersionStatus;
	capabilities?: string[];
	allowedIps: string[];
	lastIp?: string | null;
	update: AgentUpdate;
	createdAt: string;
	updatedAt: string;
}

export interface AgentWithTokenResponse extends Agent {
	authToken: string;
	agentImage: string;
}

interface CreateAgentRequest {
	name: string;
	icon: string;
	allowedIps?: string[];
}

interface UpdateAgentRequest {
	name: string;
	icon: string;
	allowedIps?: string[];
}

export function hasAgentLogsCapability(agent: Pick<Agent, "capabilities">): boolean {
	return agent.capabilities?.includes(AGENT_LOGS_CAPABILITY) ?? false;
}

export function isAgentUpdateRunning({ update }: Pick<Agent, "update">): boolean {
	return update.state === "pending" || update.state === "pulling" || update.state === "replacing";
}

export function hasAgentUpdate(agent: Pick<Agent, "update">): boolean {
	return agent.update.availableVersion !== null || isAgentUpdateRunning(agent);
}

export function agentImageAtVersion(imageRef: string | null, version: string): string {
	const withoutDigest = (imageRef ?? "ghcr.io/orcacd/agent").split("@")[0];
	// A colon before the last slash belongs to a registry port
	const tagStart = withoutDigest.lastIndexOf(":");
	const repository =
		tagStart > withoutDigest.lastIndexOf("/") ? withoutDigest.slice(0, tagStart) : withoutDigest;
	// Main builds are followed through the "main" tag
	const tag = version.startsWith("main-") ? "main" : version.replace(/^v/, "");
	return `${repository}:${tag}`;
}

export function upgradeAgent(id: string): Promise<Agent> {
	return fetcher<Agent>(`/agents/${id}/upgrade`, "POST");
}

export function createAgent(data: CreateAgentRequest): Promise<AgentWithTokenResponse> {
	return fetcher<AgentWithTokenResponse>("/agents", "POST", data);
}

export function updateAgent(id: string, data: UpdateAgentRequest): Promise<Agent> {
	return fetcher<Agent>(`/agents/${id}`, "PUT", data);
}

export function rotateAgentToken(id: string): Promise<AgentWithTokenResponse> {
	return fetcher<AgentWithTokenResponse>(`/agents/${id}/rotate-token`, "POST");
}

export function deleteAgent(id: string): Promise<void> {
	return fetcher(`/agents/${id}`, "DELETE");
}

export function useAgents({ enabled = true }: { enabled?: boolean } = {}) {
	return useFetch<Agent[]>(enabled ? "/agents" : null);
}

export function useAgent(id: string | null) {
	return useFetch<Agent>(id === null ? null : `/agents/${id}`);
}

import { fetcher } from "./api";

export const AGENT_LOGS_CAPABILITY = "agent-logs";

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
	createdAt: string;
	updatedAt: string;
}

export interface AgentWithTokenResponse extends Agent {
	authToken: string;
	agentImage: string;
}

export interface CreateAgentRequest {
	name: string;
	icon: string;
	allowedIps?: string[];
}

export interface UpdateAgentRequest {
	name: string;
	icon: string;
	allowedIps?: string[];
}

export function hasAgentLogsCapability(agent: Pick<Agent, "capabilities">): boolean {
	return agent.capabilities?.includes(AGENT_LOGS_CAPABILITY) ?? false;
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

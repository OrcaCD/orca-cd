import type { BranchDefinitions, RecordedRequest } from "../../mock/gitea/store.ts";
import { mockControl } from "./mock-control.ts";
import { GITEA_MOCK_API_PORT, GITEA_MOCK_CONTROL_URL } from "../const.ts";

const GITEA_MOCK_HOST_URL = `https://host.docker.internal:${GITEA_MOCK_API_PORT}`;

export function repoUrl(name: string) {
	return `${GITEA_MOCK_HOST_URL}/${name}`;
}

const control = mockControl("Gitea", `${GITEA_MOCK_CONTROL_URL}/__control/repos`);

export async function createRepo(
	name: string,
	options: { branches?: BranchDefinitions; token?: string } = {},
) {
	await control(name, "PUT", options);
}

export async function commit(
	name: string,
	{
		branch = "main",
		files,
		message,
	}: { branch?: string; files: Record<string, string | null>; message?: string },
) {
	const response = await control(`${name}/files`, "PUT", { branch, files, message });
	return (await response.json()) as { sha: string; message: string };
}

/** Makes a real signed commit the head of the branch, see pushSignedCommit in the mock */
export async function pushSignedCommit(
	name: string,
	signedCommit: {
		branch?: string;
		sha: string;
		message: string;
		payload: string;
		signature: string;
		files: Record<string, string>;
	},
) {
	await control(`${name}/signed-commit`, "PUT", { branch: "main", ...signedCommit });
}

export async function requireToken(name: string, token: string | null) {
	await control(`${name}/token`, "PUT", { token });
}

export async function requests(name: string) {
	return (await (await control(`${name}/requests`, "GET")).json()) as RecordedRequest[];
}

export async function deleteRepo(name: string) {
	await control(name, "DELETE");
}

import type { RecordedRequest } from "../../mock/receiver/store.ts";
import { mockControl } from "./mock-control.ts";
import { expect } from "@playwright/test";
import { RECEIVER_MOCK_API_PORT, RECEIVER_MOCK_CONTROL_URL } from "../const.ts";

const RECEIVER_MOCK_HOST_URL = `http://host.docker.internal:${RECEIVER_MOCK_API_PORT}`;

export function hookUrl(name: string) {
	return `${RECEIVER_MOCK_HOST_URL}/hooks/${name}`;
}

const control = mockControl("Receiver", `${RECEIVER_MOCK_CONTROL_URL}/__control/hooks`);

export async function receivedRequests(name: string) {
	return (await (await control(name, "GET")).json()) as RecordedRequest[];
}

export async function receivedMessages(name: string) {
	return (await receivedRequests(name)).map(
		(request) => (JSON.parse(request.body) as { message: string }).message,
	);
}

export async function clearRequests(name: string) {
	await control(name, "DELETE");
}

export async function setStatus(name: string, status: number, location?: string) {
	await control(`${name}/status`, "PUT", { status, location });
}

export async function waitForMessages(name: string, count: number, timeout = 30_000) {
	await expect.poll(async () => (await receivedRequests(name)).length, { timeout }).toBe(count);
	return receivedMessages(name);
}

import useSWR, { type SWRConfiguration } from "swr";
import { m } from "@/lib/paraglide/messages";

export const API_BASE = "/api/v1";
export const PROFILE_PATH = "/auth/profile";
export const PROFILE_URL = API_BASE + PROFILE_PATH;

// Plain text body returned by the hub for blocked requests in demo mode
const DEMO_BLOCKED_MESSAGE = "This action is not allowed in demo mode.";

function fallbackErrorMessage(res: Response): string {
	if (res.statusText) {
		return res.statusText;
	}

	return `Request failed with status ${res.status}`;
}

function parseErrorMessage(body: string): string | null {
	const trimmed = body.trim();
	if (!trimmed) {
		return null;
	}

	try {
		const parsed = JSON.parse(trimmed) as Partial<Record<"error" | "message", unknown>>;
		const error = parsed.error;
		if (typeof error === "string" && error.trim()) {
			return error;
		}

		const message = parsed.message;
		if (typeof message === "string" && message.trim()) {
			return message;
		}
	} catch {
		// Ignore parse errors and fall back to plain text handling.
	}

	if (trimmed.startsWith("<")) {
		return null;
	}

	return trimmed;
}

async function getErrorMessage(res: Response): Promise<string> {
	const body = await res.text().catch(() => "");
	if (res.status === 403 && body.trim() === DEMO_BLOCKED_MESSAGE) {
		return m.demoActionNotAllowed();
	}

	const parsedError = parseErrorMessage(body);
	if (parsedError) {
		return parsedError;
	}

	return fallbackErrorMessage(res);
}

export class ApiError extends Error {
	status: number;
	body: Record<string, unknown>;

	constructor(message: string, status: number, body: Record<string, unknown> = {}) {
		super(message);
		this.name = "ApiError";
		this.status = status;
		this.body = body;
	}
}

let unauthorizedHandler: (() => void) | undefined;

// Called when a request is rejected with 401, except for loading the profile,
// which the handler does itself.
export function setUnauthorizedHandler(handler: (() => void) | undefined): void {
	unauthorizedHandler = handler;
}

async function fetchWrapper<JSON = any>(input: RequestInfo, init?: RequestInit): Promise<JSON> {
	const res = await fetch(input, { ...init });
	if (!res.ok) {
		const loadsProfile = input === PROFILE_URL && (init?.method ?? "GET") === "GET";
		if (res.status === 401 && !loadsProfile) {
			unauthorizedHandler?.();
		}
		const body = await res
			.clone()
			.json()
			.catch(() => null);
		throw new ApiError(
			await getErrorMessage(res),
			res.status,
			body && typeof body === "object" ? body : {},
		);
	}
	return (await res.json()) as JSON;
}

export async function fetcher<JSON extends Record<string, any> | void = any>(
	url: string,
	method: "GET" | "POST" | "PUT" | "DELETE" = "GET",
	data?: Record<string, any>,
	additionalHeaders?: Record<string, string>,
) {
	const requestURL = url.startsWith(`${API_BASE}/`) ? url : API_BASE + url;
	return await fetchWrapper<JSON>(requestURL, {
		method,
		headers: data
			? { "Content-Type": "application/json", ...additionalHeaders }
			: additionalHeaders,
		body: data ? JSON.stringify(data) : undefined,
	});
}

export const useFetch = <JSON extends Record<string, any> = any>(
	url: string | null,
	config?: SWRConfiguration,
) => {
	const requestURL = url && !/^https?:\/\//.test(url) ? API_BASE + url : url;
	return useSWR<JSON>(requestURL, fetchWrapper, config);
};

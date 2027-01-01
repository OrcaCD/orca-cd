import { mutate } from "swr";
import { API_BASE } from "./api";

const PROFILE_URL = `${API_BASE}/auth/profile`;

const listeners = new Set<{ url: string; onChange: () => void }>();

/**
 * Calls back when the hub announces a change below a path. Only needed for lists that load page by
 * page, as SWR leaves those out when it updates its cache by a filter.
 */
export function onUpdate(path: string, onChange: () => void): () => void {
	const listener = { url: API_BASE + path, onChange };
	listeners.add(listener);
	return () => listeners.delete(listener);
}

let es: EventSource | undefined = undefined;

export function connect(onUnauthorized?: () => void): void {
	if (es) {
		return;
	}

	es = new EventSource(`${API_BASE}/events`);

	es.addEventListener("update", async (e) => {
		const event = JSON.parse(e.data) as { urls: string[] };
		// A changed profile can change the permissions, and with them what every list returns
		const all = event.urls.includes(PROFILE_URL);
		const changed = (url: string) => all || event.urls.some((prefix) => url.startsWith(prefix));
		for (const { url, onChange } of listeners) {
			if (changed(url)) {
				onChange();
			}
		}
		await mutate((key) => typeof key === "string" && changed(key));
	});

	es.addEventListener("unauthorized", () => {
		disconnect();
		onUnauthorized?.();
	});
}

export function disconnect(): void {
	es?.close();
	es = undefined;
}

export type StreamStatus = "connecting" | "live" | "ended";

const RETRY_BASE_MS = 1_000;
const RETRY_MAX_MS = 30_000;
const HIDDEN_CLOSE_MS = 30_000;

export type StreamHttpErrorHandler = (status: number, message: string | null) => string | null;

export function connectEventStream<T>({
	getUrl,
	eventName,
	finalReasons,
	onData,
	onStatus,
	onHttpError,
}: {
	getUrl: () => string;
	eventName: string;
	finalReasons: ReadonlySet<string>;
	onData: (data: T) => void;
	onStatus: (status: StreamStatus, endReason: string | null, endError?: string | null) => void;
	onHttpError?: StreamHttpErrorHandler;
}): () => void {
	let controller: AbortController | undefined;
	let retryTimer: ReturnType<typeof setTimeout> | undefined;
	let hiddenTimer: ReturnType<typeof setTimeout> | undefined;
	let attempts = 0;
	let finished = false;
	let suspended = false;
	let closed = false;

	const close = () => {
		controller?.abort();
		controller = undefined;
		clearTimeout(retryTimer);
		retryTimer = undefined;
	};

	const finish = (endReason: string, endError: string | null = null) => {
		finished = true;
		close();
		onStatus("ended", endReason, endError);
	};

	const retry = () => {
		if (finished || suspended || closed) {
			return;
		}
		close();
		onStatus("connecting", null, null);
		retryTimer = setTimeout(open, Math.min(RETRY_BASE_MS * 2 ** attempts, RETRY_MAX_MS));
		attempts++;
	};

	const handleEvent = (type: string, data: string) => {
		if (type === eventName) {
			attempts = 0;
			onData(JSON.parse(data) as T);
			return;
		}
		if (type === "end") {
			const payload = JSON.parse(data) as { reason: string; error?: string };
			if (finalReasons.has(payload.reason)) {
				finish(payload.reason, payload.error || null);
			} else {
				retry();
			}
			return;
		}
		if (type === "unauthorized") {
			finish("unauthorized");
		}
	};

	function open() {
		retryTimer = undefined;
		if (controller || finished || suspended || closed) {
			return;
		}

		const abort = new AbortController();
		controller = abort;

		const run = async () => {
			let reader: ReadableStreamDefaultReader<Uint8Array> | undefined;
			try {
				const response = await fetch(getUrl(), {
					headers: { Accept: "text/event-stream" },
					credentials: "same-origin",
					signal: abort.signal,
				});
				if (abort.signal.aborted || finished || closed) {
					return;
				}
				if (!response.ok) {
					let message: string | null = null;
					try {
						const body = (await response.json()) as { error?: unknown };
						if (typeof body.error === "string" && body.error.trim() !== "") {
							message = body.error;
						}
					} catch {
						// Ignore non-JSON error responses.
					}
					const finalReason = onHttpError?.(response.status, message) ?? null;
					if (finalReason) {
						finish(finalReason, message);
						return;
					}
					retry();
					return;
				}
				if (!response.body) {
					retry();
					return;
				}

				onStatus("live", null, null);
				reader = response.body.getReader();
				const decoder = new TextDecoder();
				let buffer = "";
				let eventType = "message";
				let dataLines: string[] = [];

				const dispatch = () => {
					if (dataLines.length === 0) {
						eventType = "message";
						return;
					}
					const data = dataLines.join("\n");
					const type = eventType;
					eventType = "message";
					dataLines = [];
					handleEvent(type, data);
				};

				const processLine = (rawLine: string) => {
					const line = rawLine.endsWith("\r") ? rawLine.slice(0, -1) : rawLine;
					if (line === "") {
						dispatch();
						return;
					}
					if (line.startsWith(":")) {
						return;
					}
					const colon = line.indexOf(":");
					const field = colon === -1 ? line : line.slice(0, colon);
					let value = colon === -1 ? "" : line.slice(colon + 1);
					if (value.startsWith(" ")) {
						value = value.slice(1);
					}
					if (field === "event") {
						eventType = value;
					} else if (field === "data") {
						dataLines.push(value);
					}
				};

				while (true) {
					const { done, value } = await reader.read();
					if (abort.signal.aborted || finished || closed) {
						return;
					}
					if (done) {
						buffer += decoder.decode();
						if (buffer.length > 0) {
							processLine(buffer);
						}
						dispatch();
						break;
					}
					buffer += decoder.decode(value, { stream: true });
					let newline = buffer.indexOf("\n");
					while (newline !== -1) {
						processLine(buffer.slice(0, newline));
						buffer = buffer.slice(newline + 1);
						if (abort.signal.aborted || finished || closed) {
							return;
						}
						newline = buffer.indexOf("\n");
					}
				}

				if (!abort.signal.aborted && !finished && !suspended && !closed) {
					retry();
				}
			} catch {
				if (!abort.signal.aborted && !finished && !suspended && !closed) {
					retry();
				}
			} finally {
				try {
					await reader?.cancel();
				} catch {
					// Reader may already be closed when the request aborts.
				}
			}
		};

		void run();
	}

	const onVisibilityChange = () => {
		if (document.visibilityState === "hidden") {
			hiddenTimer = setTimeout(() => {
				suspended = !finished;
				close();
			}, HIDDEN_CLOSE_MS);
			return;
		}
		clearTimeout(hiddenTimer);
		if (suspended) {
			suspended = false;
			attempts = 0;
			onStatus("connecting", null, null);
			open();
		}
	};

	open();
	document.addEventListener("visibilitychange", onVisibilityChange);

	return () => {
		closed = true;
		document.removeEventListener("visibilitychange", onVisibilityChange);
		clearTimeout(hiddenTimer);
		close();
	};
}

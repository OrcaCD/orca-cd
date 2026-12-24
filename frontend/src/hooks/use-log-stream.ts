import { useEffect, useRef, useState } from "react";
import {
	lineKey,
	MAX_LOG_LINES,
	repeatedKeys,
	type LogLine,
	type LogsEvent,
} from "@/lib/container-logs";
import { connectEventStream, type StreamStatus } from "@/lib/event-stream";

const INITIAL_TAIL = 1_000;
const FLUSH_MS = 100;
const FINAL_REASONS = new Set(["container_gone", "completed", "not_found", "unavailable"]);

interface LogBuffer {
	key: string;
	lines: LogLine[];
	dropped: number;
	nextId: number;
}

function followUrl(streamUrl: string, last: LogLine | undefined) {
	const params = new URLSearchParams({ follow: "true" });
	if (last) {
		params.set("since", last.timestamp);
		params.set("tail", String(MAX_LOG_LINES));
	} else {
		params.set("tail", String(INITIAL_TAIL));
	}
	return `${streamUrl}?${params}`;
}

export function useLogStream({ streamUrl, runId }: { streamUrl: string; runId: string }) {
	const buffer = useRef<LogBuffer>({ key: streamUrl, lines: [], dropped: 0, nextId: 0 });
	const [view, setView] = useState<{ key: string; lines: LogLine[]; dropped: number }>({
		key: streamUrl,
		lines: [],
		dropped: 0,
	});
	const [connection, setConnection] = useState<{
		status: StreamStatus;
		endReason: string | null;
		endError: string | null;
	}>({ status: "connecting", endReason: null, endError: null });

	useEffect(() => {
		if (buffer.current.key !== streamUrl) {
			buffer.current = { key: streamUrl, lines: [], dropped: 0, nextId: 0 };
		}
		const store = buffer.current;

		let flushTimer: ReturnType<typeof setTimeout> | undefined;
		let repeated = new Set<string>();

		const flush = () => {
			flushTimer = undefined;
			setView({ key: streamUrl, lines: store.lines, dropped: store.dropped });
		};

		const append = (event: LogsEvent) => {
			const added = repeated.size
				? event.lines.filter((line) => !repeated.delete(lineKey(line)))
				: event.lines;
			store.dropped += event.droppedLines;
			store.lines = [
				...store.lines,
				...added.map((line) => ({ ...line, id: store.nextId++ })),
			].slice(-MAX_LOG_LINES);
			flushTimer ??= setTimeout(flush, FLUSH_MS);
		};

		const disconnect = connectEventStream<LogsEvent>({
			getUrl: () => {
				repeated = repeatedKeys(store.lines);
				return followUrl(streamUrl, store.lines.at(-1));
			},
			eventName: "log",
			finalReasons: FINAL_REASONS,
			onData: append,
			onStatus: (status, endReason, endError = null) =>
				setConnection({ status, endReason, endError }),
		});

		return () => {
			clearTimeout(flushTimer);
			disconnect();
			setConnection({ status: "connecting", endReason: null, endError: null });
		};
		// Not used above, but a source that restarted has to be connected to again.
	}, [streamUrl, runId]);

	return {
		lines: view.key === streamUrl ? view.lines : [],
		dropped: view.key === streamUrl ? view.dropped : 0,
		status: connection.status,
		endReason: connection.endReason,
		endError: connection.endError,
	};
}

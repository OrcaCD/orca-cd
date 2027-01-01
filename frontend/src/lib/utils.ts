import { getLocale } from "@/lib/paraglide/runtime";

export { cn } from "cn";

export function toSearchableText(value: unknown): string {
	if (value === null || value === undefined) {
		return "";
	}

	if (value instanceof Date) {
		return value.toISOString().toLowerCase();
	}

	if (Array.isArray(value)) {
		return value.map(toSearchableText).join(" ");
	}

	switch (typeof value) {
		case "string":
			return value.toLowerCase();
		case "number":
		case "boolean":
		case "bigint":
			return String(value).toLowerCase();
		case "object":
			return Object.values(value as Record<string, unknown>)
				.map(toSearchableText)
				.join(" ");
		default:
			return "";
	}
}

export function errorMessage(error: unknown, fallback: string): string {
	return error instanceof Error ? error.message : fallback;
}

export function shortCommit(commit: string): string {
	return commit.slice(0, 7);
}

export function toggled<T>(items: readonly T[], item: T): T[] {
	return items.includes(item) ? items.filter((other) => other !== item) : [...items, item];
}

const relativeTimeUnits: [Intl.RelativeTimeFormatUnit, number][] = [
	["year", 365 * 24 * 60 * 60],
	["month", 30 * 24 * 60 * 60],
	["day", 24 * 60 * 60],
	["hour", 60 * 60],
	["minute", 60],
];

const relativeTimeFormatters = new Map<string, Intl.RelativeTimeFormat>();

// Creating a formatter is expensive, and every timestamp on the page is formatted again each minute.
function relativeTimeFormatter(locale: string): Intl.RelativeTimeFormat {
	let formatter = relativeTimeFormatters.get(locale);
	if (!formatter) {
		formatter = new Intl.RelativeTimeFormat(locale, { numeric: "auto" });
		relativeTimeFormatters.set(locale, formatter);
	}
	return formatter;
}

export function formatRelativeTime(value: string | Date, now = Date.now()): string {
	const seconds = Math.round((new Date(value).getTime() - now) / 1000);
	const formatter = relativeTimeFormatter(getLocale());
	for (const [unit, unitSeconds] of relativeTimeUnits) {
		if (Math.abs(seconds) >= unitSeconds) {
			return formatter.format(Math.round(seconds / unitSeconds), unit);
		}
	}
	return formatter.format(seconds, "second");
}

const dayInMs = 24 * 60 * 60 * 1000;

export function startOfDay(date: Date): number {
	return new Date(date.getFullYear(), date.getMonth(), date.getDate()).getTime();
}

export function formatDay(date: Date, now = new Date()): string {
	const daysAgo = Math.round((startOfDay(now) - startOfDay(date)) / dayInMs);
	if (daysAgo === 0 || daysAgo === 1) {
		const label = relativeTimeFormatter(getLocale()).format(-daysAgo, "day");
		return label.charAt(0).toUpperCase() + label.slice(1);
	}

	return new Intl.DateTimeFormat(getLocale(), {
		weekday: "long",
		day: "numeric",
		month: "long",
		year: date.getFullYear() === now.getFullYear() ? undefined : "numeric",
	}).format(date);
}

/** Formats an interval in its largest whole unit, e.g. 300 → "5m", 7200 → "2h", 90 → "90s". */
export function formatInterval(seconds: number): string {
	if (seconds > 0 && seconds % 3600 === 0) {
		return `${seconds / 3600}h`;
	}
	if (seconds > 0 && seconds % 60 === 0) {
		return `${seconds / 60}m`;
	}
	return `${seconds}s`;
}

export function formatDuration(ms: number): string {
	const seconds = Math.max(0, Math.round(ms / 1000));
	if (seconds < 60) {
		return `${seconds}s`;
	}
	const minutes = Math.floor(seconds / 60);
	if (minutes < 60) {
		return `${minutes}m ${seconds % 60}s`;
	}
	const hours = Math.floor(minutes / 60);
	if (hours < 24) {
		return `${hours}h ${minutes % 60}m`;
	}
	return `${Math.floor(hours / 24)}d ${hours % 24}h`;
}

const byteUnits = ["B", "KiB", "MiB", "GiB", "TiB"];

export function formatBytes(bytes: number): string {
	let value = Math.max(0, bytes);
	let unit = 0;
	while (value >= 1024 && unit < byteUnits.length - 1) {
		value /= 1024;
		unit++;
	}
	const formatted = new Intl.NumberFormat(getLocale(), {
		maximumFractionDigits: unit === 0 ? 0 : 1,
	}).format(value);
	return `${formatted} ${byteUnits[unit]}`;
}

export function formatByteRate(bytesPerSecond: number): string {
	return `${formatBytes(bytesPerSecond)}/s`;
}

export const isApple = /Mac|iPod|iPhone|iPad/.test(navigator.platform);

export function groupBy<T, K>(items: T[], getKey: (item: T) => K): Map<K, T[]> {
	const groups = new Map<K, T[]>();
	for (const item of items) {
		const key = getKey(item);
		const group = groups.get(key);
		if (group) {
			group.push(item);
		} else {
			groups.set(key, [item]);
		}
	}
	return groups;
}

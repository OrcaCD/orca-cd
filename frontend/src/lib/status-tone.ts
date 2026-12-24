export type StatusTone = "ok" | "progress" | "warning" | "error" | "unknown";

/** How a status is shown, in the same colors wherever it appears. */
export interface StatusIndicator {
	label: () => string;
	tone: StatusTone;
}

export const statusDotClass: Record<StatusTone, string> = {
	ok: "bg-emerald-500 dark:bg-emerald-400",
	progress: "bg-blue-500 dark:bg-blue-400 animate-pulse",
	warning: "bg-amber-500 dark:bg-amber-400",
	error: "bg-red-500 dark:bg-red-400",
	unknown: "bg-zinc-400",
};

export const statusBarClass: Record<StatusTone, string> = {
	ok: "bg-emerald-500",
	progress: "bg-blue-500",
	warning: "bg-amber-500",
	error: "bg-red-500",
	unknown: "bg-zinc-500",
};

export type MetricTone = "default" | "ok" | "warning" | "error";

export const metricToneClass: Record<MetricTone, string> = {
	default: "",
	ok: "text-emerald-700 dark:text-emerald-400",
	warning: "text-amber-700 dark:text-amber-400",
	error: "text-red-600 dark:text-red-400",
};

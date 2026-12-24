import type { ReactNode } from "react";
import { Badge } from "@/components/ui/badge";
import { statusDotClass, type StatusTone } from "@/lib/status-tone";
import { cn } from "@/lib/utils";

const toneClass: Record<StatusTone, string> = {
	ok: "bg-emerald-500/20 text-emerald-700 dark:text-emerald-400 border-emerald-500/30",
	progress: "bg-blue-500/20 text-blue-700 dark:text-blue-400 border-blue-500/30",
	warning: "bg-amber-500/20 text-amber-700 dark:text-amber-400 border-amber-500/30",
	error: "bg-red-500/20 text-red-700 dark:text-red-400 border-red-500/30",
	unknown: "bg-zinc-500/20 text-zinc-600 dark:text-zinc-400 border-zinc-500/30",
};

export function StatusPill({ tone, children }: { tone: StatusTone; children: ReactNode }) {
	return (
		<Badge variant="outline" className={cn("px-2.5 py-1", toneClass[tone])}>
			<span className={cn("h-1.5 w-1.5 rounded-full", statusDotClass[tone])} />
			{children}
		</Badge>
	);
}

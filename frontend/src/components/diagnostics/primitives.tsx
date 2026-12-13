import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import type { MetricTone } from "@/components/overview/overview-card";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { cn } from "@/lib/utils";

const toneTextClass: Record<MetricTone, string> = {
	default: "",
	ok: "text-emerald-700 dark:text-emerald-400",
	warning: "text-amber-700 dark:text-amber-400",
	error: "text-red-600 dark:text-red-400",
};

export function Mono({ children }: { children: ReactNode }) {
	return (
		<code className="bg-muted rounded px-1.5 py-0.5 font-mono text-xs break-all">{children}</code>
	);
}

export function SubGroupLabel({
	children,
	first = false,
}: {
	children: ReactNode;
	first?: boolean;
}) {
	return (
		<div
			className={cn(
				"text-muted-foreground text-xs font-medium",
				first ? "pb-1.5" : "border-border mt-2 border-t pt-3 pb-1.5",
			)}
		>
			{children}
		</div>
	);
}

export function StatRow({
	label,
	monoSub,
	sub,
	value,
	hint,
	tone = "default",
	hintTone = "default",
}: {
	label: ReactNode;
	monoSub?: string;
	sub?: ReactNode;
	value: ReactNode;
	hint?: ReactNode;
	tone?: MetricTone;
	hintTone?: MetricTone;
}) {
	return (
		<div className="flex items-start justify-between gap-4 py-2.5 first:pt-0 last:pb-0">
			<div className="min-w-0">
				<div className="text-sm">{label}</div>
				{monoSub ? (
					<code className="text-muted-foreground font-mono text-[11px]">{monoSub}</code>
				) : null}
				{sub ? <div className="text-muted-foreground text-xs">{sub}</div> : null}
			</div>
			<div className="flex shrink-0 flex-col items-end gap-0.5 text-right">
				<div
					className={cn(
						"flex items-center gap-1.5 text-sm font-medium tabular-nums",
						toneTextClass[tone],
					)}
				>
					{value}
				</div>
				{hint ? (
					<span
						className={cn(
							"text-xs tabular-nums",
							hintTone === "default" ? "text-muted-foreground" : toneTextClass[hintTone],
						)}
					>
						{hint}
					</span>
				) : null}
			</div>
		</div>
	);
}

export function DetailCard({
	title,
	description,
	icon: Icon,
	children,
}: {
	title: string;
	description?: string;
	icon: LucideIcon;
	children: ReactNode;
}) {
	return (
		<Card>
			<CardHeader className="gap-0.5">
				<CardTitle className="flex items-center gap-2 text-sm font-medium">
					<Icon className="text-muted-foreground size-4" aria-hidden="true" />
					{title}
				</CardTitle>
				{description ? <CardDescription className="text-xs">{description}</CardDescription> : null}
			</CardHeader>
			<CardContent>{children}</CardContent>
		</Card>
	);
}

export function DiscretePips({
	total,
	active,
	idle = 0,
	warn = false,
}: {
	total: number;
	active: number;
	idle?: number;
	warn?: boolean;
}) {
	return (
		<span className="inline-flex items-center gap-1" aria-hidden="true">
			{Array.from({ length: total }, (_, index) => {
				const isActive = index < active;
				const isIdle = !isActive && index < active + idle;
				return (
					<span
						key={index}
						className={cn(
							"size-2 rounded-full",
							isActive
								? warn
									? "bg-amber-500 dark:bg-amber-400"
									: "bg-primary"
								: isIdle
									? "bg-primary/35"
									: "bg-muted ring-foreground/10 ring-1 ring-inset",
						)}
					/>
				);
			})}
		</span>
	);
}

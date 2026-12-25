import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { metricToneClass, type MetricTone } from "@/lib/status-tone";
import { MetricCardHeader } from "@/components/metric-card";
import { Card, CardContent } from "@/components/ui/card";
import { cn } from "@/lib/utils";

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
						metricToneClass[tone],
					)}
				>
					{value}
				</div>
				{hint ? (
					<span
						className={cn(
							"text-xs tabular-nums",
							hintTone === "default" ? "text-muted-foreground" : metricToneClass[hintTone],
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
	icon,
	children,
}: {
	title: string;
	description?: string;
	icon: LucideIcon;
	children: ReactNode;
}) {
	return (
		<Card>
			<MetricCardHeader icon={icon} title={title} description={description} />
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

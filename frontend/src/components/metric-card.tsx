import type { LucideIcon } from "lucide-react";
import type { ReactNode } from "react";
import { CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { cn } from "@/lib/utils";
import { metricToneClass, type MetricTone } from "@/lib/status-tone";

export function MetricCardHeader({
	icon: Icon,
	title,
	description,
}: {
	icon: LucideIcon;
	title: ReactNode;
	description?: ReactNode;
}) {
	return (
		<CardHeader className="gap-0.5">
			<CardTitle className="flex items-center gap-2 text-sm font-medium">
				<Icon className="size-4 text-muted-foreground" />
				{title}
			</CardTitle>
			{description ? <CardDescription className="text-xs">{description}</CardDescription> : null}
		</CardHeader>
	);
}

/** Headline number of an overview card with its unit, e.g. "1 / 2 online". */
export function Metric({
	value,
	label,
	tone = "default",
}: {
	value: ReactNode;
	label: ReactNode;
	tone?: MetricTone;
}) {
	return (
		<div className="flex items-baseline gap-2">
			<span
				className={cn(
					"text-3xl leading-none font-semibold tracking-tight tabular-nums",
					metricToneClass[tone],
				)}
			>
				{value}
			</span>
			<span className="text-sm text-muted-foreground">{label}</span>
		</div>
	);
}

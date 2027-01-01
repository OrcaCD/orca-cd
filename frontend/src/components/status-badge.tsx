import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { Badge } from "@/components/ui/badge";
import { statusDotClass, type StatusIndicator, type StatusTone } from "@/lib/status-tone";
import { cn } from "@/lib/utils";

const badgeStyles: Record<
	StatusTone,
	{ variant: "success" | "destructive" | "secondary"; className?: string }
> = {
	ok: { variant: "success" },
	progress: { variant: "secondary" },
	warning: {
		variant: "secondary",
		className: "bg-amber-500/20 text-amber-700 dark:text-amber-400",
	},
	error: { variant: "destructive" },
	unknown: { variant: "secondary" },
};

export function StatusBadge({ status, hint }: { status: StatusIndicator; hint?: string }) {
	const { variant, className } = badgeStyles[status.tone];
	const content = (
		<>
			<span
				className={cn("h-2 w-2 rounded-full", statusDotClass[status.tone])}
				aria-hidden="true"
			/>
			{status.label()}
		</>
	);

	return (
		<div className="flex items-center gap-2">
			{hint ? (
				<InfoTooltip>
					<InfoTooltipTrigger
						render={
							<Badge tabIndex={0} variant={variant} className={cn("cursor-help", className)} />
						}
					>
						{content}
					</InfoTooltipTrigger>
					<InfoTooltipContent>{hint}</InfoTooltipContent>
				</InfoTooltip>
			) : (
				<Badge variant={variant} className={className}>
					{content}
				</Badge>
			)}
		</div>
	);
}

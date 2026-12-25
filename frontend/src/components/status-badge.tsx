import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { Badge } from "@/components/ui/badge";
import { statusDotClass, type StatusIndicator } from "@/lib/status-tone";
import { cn } from "@/lib/utils";

export function StatusBadge({ status, hint }: { status: StatusIndicator; hint?: string }) {
	const variant =
		status.tone === "ok" ? "success" : status.tone === "error" ? "destructive" : "secondary";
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
						render={<Badge tabIndex={0} variant={variant} className="cursor-help" />}
					>
						{content}
					</InfoTooltipTrigger>
					<InfoTooltipContent>{hint}</InfoTooltipContent>
				</InfoTooltip>
			) : (
				<Badge variant={variant}>{content}</Badge>
			)}
		</div>
	);
}

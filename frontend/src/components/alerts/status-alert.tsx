import type { ReactNode } from "react";
import { AlertTriangleIcon, CheckCircle2Icon, OctagonAlertIcon } from "lucide-react";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { cn } from "@/lib/utils";

const tones = {
	success: {
		Icon: CheckCircle2Icon,
		className:
			"border-green-200 bg-green-50 text-green-900 dark:border-green-900 dark:bg-green-950 dark:text-green-50",
	},
	warning: {
		Icon: AlertTriangleIcon,
		className:
			"border-amber-200 bg-amber-50 text-amber-900 dark:border-amber-900 dark:bg-amber-950 dark:text-amber-50",
	},
	error: {
		Icon: OctagonAlertIcon,
		className:
			"border-red-200 bg-red-50 text-red-900 dark:border-red-900 dark:bg-red-950 dark:text-red-50",
	},
};

export function StatusAlert({
	tone,
	title,
	children,
	className,
}: {
	tone: keyof typeof tones;
	title: string;
	children: ReactNode;
	className?: string;
}) {
	const { Icon, className: toneClass } = tones[tone];
	return (
		<Alert className={cn(toneClass, className)}>
			<Icon />
			<AlertTitle>{title}</AlertTitle>
			<AlertDescription className="text-foreground text-wrap">{children}</AlertDescription>
		</Alert>
	);
}

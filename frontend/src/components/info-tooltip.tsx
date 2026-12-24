import { Popover } from "@base-ui/react/popover";
import { InfoIcon } from "lucide-react";
import { useState, type ComponentProps, type ReactElement, type ReactNode } from "react";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";
import { Label } from "@/components/ui/label";

// Action and navigation controls keep Tooltip so taps still perform their primary action.
export function InfoTooltip({ children }: { children: ReactNode }) {
	const [open, setOpen] = useState(false);
	return (
		<Popover.Root open={open} onOpenChange={setOpen}>
			<Tooltip disabled={open}>{children}</Tooltip>
		</Popover.Root>
	);
}

export function InfoTooltipTrigger({
	render,
	nativeButton = !render,
	...props
}: Omit<ComponentProps<"button">, "ref"> & { render?: ReactElement; nativeButton?: boolean }) {
	return (
		<TooltipTrigger
			render={<Popover.Trigger render={render} nativeButton={nativeButton} />}
			tabIndex={0}
			{...props}
		/>
	);
}

export function InfoTooltipContent({
	children,
	className,
	side = "top",
	sideOffset = 4,
	align = "center",
	alignOffset = 0,
}: {
	children: ReactNode;
	className?: string;
} & Pick<Popover.Positioner.Props, "side" | "sideOffset" | "align" | "alignOffset">) {
	return (
		<>
			<TooltipContent {...{ className, side, sideOffset, align, alignOffset }}>
				{children}
			</TooltipContent>
			<Popover.Portal>
				<Popover.Positioner
					side={side}
					sideOffset={sideOffset}
					align={align}
					alignOffset={alignOffset}
					className="isolate z-50"
				>
					<Popover.Popup
						aria-label={m.details()}
						className={cn(
							"flex w-fit max-w-[min(20rem,calc(100vw-2rem))] flex-col gap-1.5 rounded-md bg-foreground px-3 py-2 text-xs text-background shadow-md outline-none",
							className,
						)}
					>
						{children}
					</Popover.Popup>
				</Popover.Positioner>
			</Popover.Portal>
		</>
	);
}

function InfoIconTooltip({ children }: { children: ReactNode }) {
	return (
		<InfoTooltip>
			<InfoTooltipTrigger
				type="button"
				aria-label={m.details()}
				className="inline-flex min-h-6 min-w-6 cursor-help items-center justify-center"
			>
				<InfoIcon aria-hidden="true" className="size-3.5 cursor-help text-muted-foreground" />
			</InfoTooltipTrigger>
			<InfoTooltipContent>{children}</InfoTooltipContent>
		</InfoTooltip>
	);
}

export function LabelWithInfo({
	info,
	...labelProps
}: { info: ReactNode } & ComponentProps<typeof Label>) {
	return (
		<div className="flex items-center gap-1.5">
			<Label {...labelProps} />
			<InfoIconTooltip>{info}</InfoIconTooltip>
		</div>
	);
}

import type { defineStepper } from "@stepperize/react";
import { type ReactNode, useEffect, useRef } from "react";
import { Button } from "@/components/ui/button";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";

type WizardStepper = Pick<
	ReturnType<typeof defineStepper>["Stepper"],
	"List" | "Trigger" | "Indicator" | "Prev" | "Next"
> & {
	Item: (props: { className: string; children: ReactNode }) => ReactNode;
};

/** The numbered steps at the top of a wizard dialog. They show the progress, but don't navigate. */
export function WizardSteps({
	Stepper,
	currentIndex,
	labels,
}: {
	Stepper: WizardStepper;
	currentIndex: number;
	/** Names the steps for screen readers, as their numbers are hidden from them. */
	labels: string[];
}) {
	return (
		<Stepper.List className="flex list-none gap-2 flex-row items-center justify-between">
			{(_step, index) => (
				<>
					{index > 0 && (
						<hr
							aria-hidden
							className={cn(
								"h-0.5 min-w-4 flex-1 self-center transition-[background-color] duration-300 ease-out",
								index <= currentIndex ? "bg-primary" : "bg-muted",
							)}
						/>
					)}
					<Stepper.Item className="relative flex shrink-0 items-center gap-2">
						<Stepper.Trigger
							render={(props) => (
								<Button
									className="rounded-full cursor-default"
									variant={index > currentIndex ? "secondary" : "default"}
									size="icon"
									{...props}
									aria-label={labels[index]}
									onClick={(e) => e.preventDefault()}
								>
									<Stepper.Indicator>{index + 1}</Stepper.Indicator>
								</Button>
							)}
						/>
					</Stepper.Item>
				</>
			)}
		</Stepper.List>
	);
}

/** Buttons of a wizard, which may show a result after the step that submits the form. */
export function WizardNavigation({
	Stepper,
	action,
	isFirst,
	onNext,
	onClose,
	isSubmitting,
	submitLabel,
}: {
	Stepper: WizardStepper;
	/** What the current step ends with. */
	action: "next" | "submit" | "done";
	isFirst: boolean;
	/** Calls `advance` once the current step is valid. */
	onNext: (advance: () => void) => void;
	onClose: () => void;
	isSubmitting: boolean;
	submitLabel: string;
}) {
	const isDone = action === "done";
	const closeButtonRef = useRef<HTMLButtonElement>(null);
	// The button that had the focus is gone.
	useEffect(() => {
		if (isDone) {
			closeButtonRef.current?.focus();
		}
	}, [isDone]);

	return (
		<div className="flex flex-wrap items-center justify-between gap-2 pt-2">
			<Button
				ref={closeButtonRef}
				type="button"
				variant="outline"
				onClick={onClose}
				disabled={isSubmitting}
			>
				{isDone ? m.close() : m.cancel()}
			</Button>
			<div className="flex flex-wrap gap-2">
				{!isFirst && !isDone && (
					<Stepper.Prev
						render={(props) => (
							<Button type="button" variant="outline" disabled={isSubmitting} {...props}>
								{m.previous()}
							</Button>
						)}
					/>
				)}
				{action === "submit" && (
					<Button type="submit" disabled={isSubmitting}>
						{isSubmitting ? m.savingDots() : submitLabel}
					</Button>
				)}
				{action === "next" && (
					<Stepper.Next
						render={(props) => (
							<Button
								{...props}
								type="button"
								disabled={isSubmitting || props.disabled}
								onClick={(e) => onNext(() => props.onClick?.(e))}
							>
								{m.next()}
							</Button>
						)}
					/>
				)}
			</div>
		</div>
	);
}

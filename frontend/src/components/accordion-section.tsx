import { type ReactNode, useState } from "react";
import {
	Accordion,
	AccordionContent,
	AccordionItem,
	AccordionTrigger,
} from "@/components/ui/accordion";

const sectionItem = "section";

export function AccordionSection({
	title,
	hint,
	defaultOpen = false,
	forceOpen = false,
	children,
}: {
	title: ReactNode;
	hint?: ReactNode;
	defaultOpen?: boolean;
	forceOpen?: boolean;
	children: ReactNode;
}) {
	const [open, setOpen] = useState(defaultOpen);

	return (
		<Accordion
			value={open || forceOpen ? [sectionItem] : []}
			onValueChange={(next) => setOpen(next.includes(sectionItem))}
		>
			<AccordionItem value={sectionItem}>
				<AccordionTrigger>
					<span className="flex items-center gap-2">
						{title}
						{hint}
					</span>
				</AccordionTrigger>
				<AccordionContent className="[&_p:not(:last-child)]:mb-0">{children}</AccordionContent>
			</AccordionItem>
		</Accordion>
	);
}

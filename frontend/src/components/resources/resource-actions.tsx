import { useState, type ReactNode } from "react";
import { Link } from "@tanstack/react-router";
import { ChevronRight, Ellipsis, Info, Trash2 } from "lucide-react";
import { DialogDropdownMenu, DialogDropdownMenuContent } from "@/components/dialog-dropdown-menu";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
	ResponsiveDialogTrigger,
} from "@/components/responsive-dialog";
import { Button } from "@/components/ui/button";
import {
	DropdownMenuGroup,
	DropdownMenuItem,
	DropdownMenuLabel,
	DropdownMenuSeparator,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";

type Details =
	| { to: "/applications/$id" | "/agents/$id" | "/repositories/$id"; id: string }
	| { description: ReactNode; content: ReactNode };

type ResourceProps = { name: string; details: Details };

function DetailsTrigger({
	name,
	details,
	menu = false,
	card = false,
}: ResourceProps & {
	menu?: boolean;
	card?: boolean;
}) {
	const [open, setOpen] = useState(false);
	const label = menu ? (
		<>
			<Info />
			{m.details()}
		</>
	) : (
		<>
			<span className="truncate" title={name}>
				{name}
			</span>
			<ChevronRight className="size-3.5 shrink-0 text-muted-foreground/70 transition-transform group-hover/name:text-primary motion-safe:group-hover/name:translate-x-0.5" />
		</>
	);
	// Stretch only the primary target over the card. Secondary links, controls and tooltips
	// are positioned above it and remain independent keyboard targets.
	const className = cn(
		"group/name flex w-fit max-w-full cursor-pointer items-center gap-1 rounded-sm text-left outline-none transition-colors hover:text-primary focus-visible:ring-2 focus-visible:ring-ring",
		card && "after:absolute after:inset-0",
	);
	if ("to" in details) {
		const link = (
			<Link to={details.to} params={{ id: details.id }} className={menu ? undefined : className}>
				{label}
			</Link>
		);
		return menu ? <DropdownMenuItem render={link} /> : link;
	}
	return (
		<ResponsiveDialog open={open} onOpenChange={setOpen}>
			<ResponsiveDialogTrigger
				nativeButton={!menu}
				render={
					menu ? (
						<DropdownMenuItem>{label}</DropdownMenuItem>
					) : (
						<button type="button" className={className}>
							{label}
						</button>
					)
				}
			/>
			<ResponsiveDialogContent className="max-h-[85dvh] overflow-y-auto sm:max-w-md">
				<ResponsiveDialogHeader className="min-w-0 pr-6">
					<ResponsiveDialogTitle className="leading-snug wrap-anywhere">
						{name}
					</ResponsiveDialogTitle>
					<ResponsiveDialogDescription className="wrap-anywhere">
						{details.description}
					</ResponsiveDialogDescription>
				</ResponsiveDialogHeader>
				{details.content}
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

export function ResourceIdentity({
	icon,
	name,
	details,
	subtitle,
	card = false,
}: ResourceProps & {
	icon: ReactNode;
	subtitle?: ReactNode;
	card?: boolean;
}) {
	const Title = card ? "h3" : "div";
	return (
		<div className={cn("flex min-w-0 items-center gap-3", card ? "flex-1" : "max-w-80")}>
			<div
				className={cn(
					"flex shrink-0 items-center justify-center rounded-lg bg-primary/8 text-primary ring-1 ring-primary/10 ring-inset",
					card ? "size-10" : "size-9",
				)}
			>
				{icon}
			</div>
			<div className="min-w-0">
				<Title
					className={cn("font-semibold tracking-tight", card && "text-[0.9375rem] leading-snug")}
					aria-label={card ? name : undefined}
				>
					<DetailsTrigger name={name} details={details} card={card} />
				</Title>
				{subtitle && (
					<div className="mt-0.5 truncate text-xs text-muted-foreground">{subtitle}</div>
				)}
			</div>
		</div>
	);
}

export function ResourceMenu({
	name,
	details,
	children,
}: ResourceProps & { children?: ReactNode }) {
	return (
		<DialogDropdownMenu>
			<DropdownMenuTrigger
				render={
					<Button
						variant="ghost"
						size="icon"
						className="text-muted-foreground hover:text-foreground"
						aria-label={m.resourceActions({ name })}
					>
						<Ellipsis className="size-5" />
					</Button>
				}
			/>
			<DialogDropdownMenuContent align="end" className="w-auto min-w-44">
				<DropdownMenuGroup>
					<DropdownMenuLabel className="max-w-56 truncate">{name}</DropdownMenuLabel>
					<DetailsTrigger name={name} details={details} menu />
					{children}
				</DropdownMenuGroup>
			</DialogDropdownMenuContent>
		</DialogDropdownMenu>
	);
}

export function DeleteResourceItem({
	title,
	description,
	onConfirm,
}: {
	title: string;
	description: string;
	onConfirm: () => void;
}) {
	return (
		<>
			<DropdownMenuSeparator />
			<ConfirmationDialog
				asDropdownItem
				title={title}
				description={description}
				onConfirm={onConfirm}
				triggerText={
					<>
						<Trash2 />
						{m.delete()}
					</>
				}
			/>
		</>
	);
}

export function DetailRow({ label, children }: { label: string; children: ReactNode }) {
	return (
		<div className="flex items-center justify-between gap-4 py-2 text-sm">
			<dt className="text-muted-foreground">{label}</dt>
			<dd className="text-right">{children}</dd>
		</div>
	);
}

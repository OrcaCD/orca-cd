// oxlint-disable react/no-children-prop
import { InfoIcon, Plus } from "lucide-react";
import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { Button } from "@/components/ui/button";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
	ResponsiveDialogTrigger,
} from "@/components/responsive-dialog";
import { useRef, useState } from "react";
import { useForm } from "@tanstack/react-form";
import { toast } from "@/components/ui/toast";
import { z } from "zod";
import { Field, FieldError, FieldGroup } from "@/components/ui/field";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { createAgent, type AgentWithTokenResponse } from "@/lib/agents";
import { isIpOrCidr, parseIpList } from "@/lib/ip";
import { m } from "@/lib/paraglide/messages";
import LucideIconPicker, { type LucideIconName } from "@/components/lucide-icon-picker";
import type { SharedDialogProps } from "@/hooks/use-shared-dialog";
import AgentSetupDialog from "./agent-setup-dialog";

export const agentSchema = z.object({
	name: z
		.string()
		.trim()
		.min(1, m.validationAgentNameRequired())
		.max(128, m.validationAgentNameMaxLength()),
	icon: z.string(),
	allowedIps: z.string().superRefine((value, ctx) => {
		const entries = parseIpList(value);
		if (entries.length > maxAllowedIps) {
			ctx.addIssue({ code: "custom", message: m.validationAgentAllowedIpsMaxCount() });
		}
		const invalid = entries.find((entry) => !isIpOrCidr(entry));
		if (invalid !== undefined) {
			ctx.addIssue({
				code: "custom",
				message: m.validationAgentAllowedIpInvalid({ value: invalid }),
			});
		}
	}),
});

const maxAllowedIps = 50;
const defaultAgentIcon: LucideIconName = "server";

/**
 * Without `open` the dialog brings its own trigger. With `open` it renders none, so the caller can
 * open one instance from several buttons (see `useSharedDialog`).
 */
export default function CreateAgentDialog({
	open: controlledOpen,
	onOpenChange,
	finalFocus,
}: Partial<SharedDialogProps>) {
	const [isSubmitting, setIsSubmitting] = useState(false);
	const [uncontrolledOpen, setUncontrolledOpen] = useState(false);
	const open = controlledOpen ?? uncontrolledOpen;
	const setOpen = onOpenChange ?? setUncontrolledOpen;
	const [createdAgent, setCreatedAgent] = useState<AgentWithTokenResponse | null>(null);
	const [isAgentSetupOpen, setIsAgentSetupOpen] = useState(false);
	// After creating, focus moves on to the setup dialog. Returning it to the trigger on the way
	// would pull it out of that dialog, the setup dialog returns it once it closes.
	const isHandingOverRef = useRef(false);

	const form = useForm({
		defaultValues: {
			name: "",
			icon: defaultAgentIcon as string,
			allowedIps: "",
		},
		validators: {
			onSubmit: agentSchema,
		},
		onSubmit: async ({ value }) => {
			setIsSubmitting(true);
			try {
				const response = await createAgent({
					name: value.name,
					icon: value.icon,
					allowedIps: parseIpList(value.allowedIps),
				});
				setCreatedAgent(response);
				isHandingOverRef.current = true;
				setIsAgentSetupOpen(true);
				setOpen(false);
				form.reset();
			} catch (err) {
				toast.add({
					type: "error",
					title: err instanceof Error ? err.message : m.failedSaveAgent(),
				});
			} finally {
				setIsSubmitting(false);
			}
		},
	});

	return (
		<>
			<ResponsiveDialog open={open} onOpenChange={(open) => setOpen(open)}>
				{controlledOpen === undefined ? (
					<ResponsiveDialogTrigger
						render={
							<Button>
								<Plus className="h-4 w-4" />
								{m.addAgent()}
							</Button>
						}
					></ResponsiveDialogTrigger>
				) : null}
				<ResponsiveDialogContent
					className="sm:max-w-106.25"
					finalFocus={finalFocus && (() => !isHandingOverRef.current && finalFocus())}
				>
					<ResponsiveDialogHeader>
						<ResponsiveDialogTitle className="flex items-center gap-2">
							{m.addAgent()}
						</ResponsiveDialogTitle>
						<ResponsiveDialogDescription className="py-2">
							{m.addAgentDescription()}
						</ResponsiveDialogDescription>
					</ResponsiveDialogHeader>

					<form
						onSubmit={async (e) => {
							e.preventDefault();
							await form.handleSubmit();
						}}
					>
						<FieldGroup>
							<form.Field
								name="name"
								children={(field) => {
									const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
									return (
										<Field data-invalid={isInvalid}>
											<Label htmlFor={field.name}>{m.name()}</Label>
											<Input
												id={field.name}
												value={field.state.value}
												onBlur={field.handleBlur}
												onChange={(e) => field.handleChange(e.target.value)}
												placeholder={m.agentNamePlaceholder()}
												autoFocus
											/>
											{isInvalid && <FieldError errors={field.state.meta.errors} />}
										</Field>
									);
								}}
							/>

							<form.Field
								name="icon"
								children={(field) => (
									<Field>
										<Label>{m.icon()}</Label>
										<LucideIconPicker
											value={field.state.value as LucideIconName}
											onValueChange={field.handleChange}
											placeholder={m.selectIcon()}
											emptyMessage={m.noIconsFound()}
										/>
									</Field>
								)}
							/>

							<form.Field
								name="allowedIps"
								children={(field) => {
									const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
									return (
										<Field data-invalid={isInvalid}>
											<div className="flex items-center gap-1.5">
												<Label htmlFor={field.name}>
													{m.agentAllowedIps()} {m.optional()}
												</Label>
												<InfoTooltip>
													<InfoTooltipTrigger
														type="button"
														aria-label={m.details()}
														className="inline-flex min-h-6 min-w-6 items-center justify-center cursor-help"
													>
														<InfoIcon
															aria-hidden="true"
															className="size-3.5 text-muted-foreground cursor-help"
														/>
													</InfoTooltipTrigger>
													<InfoTooltipContent>{m.agentAllowedIpsTooltip()}</InfoTooltipContent>
												</InfoTooltip>
											</div>
											<Textarea
												id={field.name}
												value={field.state.value}
												onBlur={field.handleBlur}
												onChange={(e) => field.handleChange(e.target.value)}
												placeholder={m.agentAllowedIpsPlaceholder()}
												className="min-h-24 font-mono text-sm"
											/>
											{isInvalid && <FieldError errors={field.state.meta.errors} />}
										</Field>
									);
								}}
							/>

							<div className="flex gap-2 pt-2">
								<Button type="submit" disabled={isSubmitting}>
									{isSubmitting ? m.savingDots() : m.addAgent()}
								</Button>
								<Button
									type="button"
									variant="outline"
									onClick={() => {
										setOpen(false);
										form.reset();
									}}
									disabled={isSubmitting}
								>
									{m.cancel()}
								</Button>
							</div>
						</FieldGroup>
					</form>
				</ResponsiveDialogContent>
			</ResponsiveDialog>

			<AgentSetupDialog
				agent={createdAgent}
				open={isAgentSetupOpen}
				onOpenChange={setIsAgentSetupOpen}
				finalFocus={finalFocus}
				onOpenChangeComplete={(nextOpen) => {
					// Keep the token in memory only while the dialog is shown.
					if (!nextOpen) {
						setCreatedAgent(null);
						isHandingOverRef.current = false;
					}
				}}
			/>
		</>
	);
}

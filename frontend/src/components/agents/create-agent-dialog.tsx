import { TextField } from "@/components/form-fields";
import { Button } from "@/components/ui/button";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { useRef, useState } from "react";
import { useForm, useStore } from "@tanstack/react-form";
import { Field, FieldGroup } from "@/components/ui/field";
import { Label } from "@/components/ui/label";
import { createAgent, type AgentWithTokenResponse } from "@/lib/agents";
import { parseIpList } from "@/lib/ip";
import { m } from "@/lib/paraglide/messages";
import LucideIconPicker, { type LucideIconName } from "@/components/lucide-icon-picker";
import type { SharedDialogProps } from "@/hooks/use-shared-dialog";
import { agentSchema } from "./agent-schema";
import AgentSetupDialog from "./agent-setup-dialog";
import { toastError } from "@/components/toast-error";
import { AllowedIpsField } from "./allowed-ips-field";

const defaultAgentIcon: LucideIconName = "server";

export default function CreateAgentDialog({ open, onOpenChange, finalFocus }: SharedDialogProps) {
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
			try {
				const response = await createAgent({
					name: value.name,
					icon: value.icon,
					allowedIps: parseIpList(value.allowedIps),
				});
				setCreatedAgent(response);
				isHandingOverRef.current = true;
				setIsAgentSetupOpen(true);
				onOpenChange(false);
				form.reset();
			} catch (err) {
				toastError(err, m.failedSaveAgent());
			}
		},
	});
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	return (
		<>
			<ResponsiveDialog open={open} onOpenChange={onOpenChange}>
				<ResponsiveDialogContent
					className="sm:max-w-106.25"
					finalFocus={() => !isHandingOverRef.current && finalFocus()}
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
							<form.Field name="name">
								{(field) => (
									<TextField
										field={field}
										label={m.name()}
										placeholder={m.agentNamePlaceholder()}
										autoFocus
									/>
								)}
							</form.Field>

							<form.Field name="icon">
								{(field) => (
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
							</form.Field>

							<form.Field name="allowedIps">
								{(field) => <AllowedIpsField field={field} compact />}
							</form.Field>

							<div className="flex gap-2 pt-2">
								<Button type="submit" disabled={isSubmitting}>
									{isSubmitting ? m.savingDots() : m.addAgent()}
								</Button>
								<Button
									type="button"
									variant="outline"
									onClick={() => {
										onOpenChange(false);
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

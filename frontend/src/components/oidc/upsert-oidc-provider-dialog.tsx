import { CheckboxField, TextField } from "@/components/form-fields";
import { Pencil, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
	ResponsiveDialogTrigger,
} from "@/components/responsive-dialog";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { createOIDCProvider, updateOIDCProvider, type OIDCProviderDetail } from "@/lib/oidc";
import { useState } from "react";
import { useForm, useStore } from "@tanstack/react-form";
import { toast } from "@/components/ui/toast";
import { z } from "zod";
import { FieldGroup } from "@/components/ui/field";
import { m } from "@/lib/paraglide/messages";
import { toastError } from "@/components/toast-error";

const providerSchema = z.object({
	name: z
		.string()
		.trim()
		.min(1, m.validationProviderNameRequired())
		.max(100, m.validationProviderNameMaxLength()),
	issuerUrl: z.url({ error: m.validationIssuerUrlInvalid(), protocol: /^https?$/ }).trim(),
	clientId: z.string().trim().min(1, m.validationClientIdRequired()),
	clientSecret: z.string().trim(),
	scopes: z.string().trim(),
	groupsClaim: z.string().trim().max(255),
	enabled: z.boolean(),
	requireVerifiedEmail: z.boolean(),
	autoSignup: z.boolean(),
});

export default function UpsertOIDCProviderDialog({
	provider,
}: {
	provider: OIDCProviderDetail | null;
}) {
	const [open, setOpen] = useState(false);

	return (
		<ResponsiveDialog open={open} onOpenChange={setOpen}>
			<ResponsiveDialogTrigger
				nativeButton={!provider}
				render={
					provider ? (
						<DropdownMenuItem>
							<Pencil className="h-4 w-4" />
							{m.edit()}
						</DropdownMenuItem>
					) : (
						<Button>
							<Plus className="h-4 w-4" />
							{m.addProvider()}
						</Button>
					)
				}
			/>
			<ResponsiveDialogContent className="sm:max-w-106.25">
				<ResponsiveDialogHeader>
					<ResponsiveDialogTitle className="flex items-center gap-2">
						{provider ? m.editProvider() : m.addProvider()}
					</ResponsiveDialogTitle>
					<ResponsiveDialogDescription className="py-2">
						{provider ? m.editProviderDescription() : m.addProviderDescription()}
					</ResponsiveDialogDescription>
				</ResponsiveDialogHeader>

				<OIDCProviderForm provider={provider} onClose={() => setOpen(false)} />
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

function OptionalLabel({ children }: { children: string }) {
	return (
		<>
			{children} <span className="text-muted-foreground font-normal">{m.optional()}</span>
		</>
	);
}

// Mounted only while the dialog is open, so neither the secret nor other unsaved values stay in it.
function OIDCProviderForm({
	provider,
	onClose,
}: {
	provider: OIDCProviderDetail | null;
	onClose: () => void;
}) {
	const form = useForm({
		defaultValues: {
			name: provider?.name ?? "",
			issuerUrl: provider?.issuerUrl ?? "",
			clientId: provider?.clientId ?? "",
			clientSecret: "",
			scopes: provider?.scopes ?? "",
			groupsClaim: provider?.groupsClaim ?? "",
			enabled: provider?.enabled ?? true,
			requireVerifiedEmail: provider?.requireVerifiedEmail ?? true,
			autoSignup: provider?.autoSignup ?? true,
		},
		validators: {
			onSubmit: provider
				? providerSchema
				: providerSchema.refine((values) => values.clientSecret !== "", {
						message: m.validationClientSecretRequired(),
						path: ["clientSecret"],
					}),
		},
		onSubmit: async ({ value }) => {
			try {
				const request = { ...value, clientSecret: value.clientSecret || undefined };
				if (provider) {
					await updateOIDCProvider(provider.id, request);
				} else {
					await createOIDCProvider(request);
				}
				toast.add({
					type: "success",
					title: provider ? m.providerUpdated() : m.providerCreated(),
				});
				onClose();
			} catch (err) {
				toastError(err, m.failedSaveProvider());
			}
		},
	});
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	return (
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
							label={m.displayName()}
							placeholder={m.displayOIDCNamePlaceholder()}
							autoFocus
						/>
					)}
				</form.Field>
				<form.Field name="issuerUrl">
					{(field) => (
						<TextField field={field} label={m.issuerUrl()} placeholder={m.issuerUrlPlaceholder()} />
					)}
				</form.Field>
				<form.Field name="clientId">
					{(field) => <TextField field={field} label={m.clientId()} />}
				</form.Field>
				<form.Field name="clientSecret">
					{(field) => (
						<TextField
							field={field}
							label={
								<>
									{m.clientSecret()}
									{provider && (
										<span className="text-muted-foreground font-normal">
											{" "}
											{m.leaveBlankKeepCurrent()}
										</span>
									)}
								</>
							}
							type="password"
							autoComplete="off"
						/>
					)}
				</form.Field>
				<form.Field name="scopes">
					{(field) => (
						<TextField
							field={field}
							label={<OptionalLabel>{m.additionalScopes()}</OptionalLabel>}
							placeholder={m.additionalScopesPlaceholder()}
						/>
					)}
				</form.Field>
				<form.Field name="groupsClaim">
					{(field) => (
						<TextField
							field={field}
							label={<OptionalLabel>{m.groupsClaim()}</OptionalLabel>}
							hint={m.groupsClaimDescription()}
							placeholder="groups"
						/>
					)}
				</form.Field>
				<form.Field name="enabled">
					{(field) => <CheckboxField field={field} label={m.enabled()} />}
				</form.Field>
				<form.Field name="requireVerifiedEmail">
					{(field) => <CheckboxField field={field} label={m.requireVerifiedEmails()} />}
				</form.Field>
				<form.Field name="autoSignup">
					{(field) => <CheckboxField field={field} label={m.allowAutoSignup()} />}
				</form.Field>

				<div className="flex gap-2 pt-2">
					<Button type="submit" disabled={isSubmitting}>
						{isSubmitting ? m.savingDots() : provider ? m.updateProvider() : m.createProvider()}
					</Button>
					<Button type="button" variant="outline" onClick={onClose} disabled={isSubmitting}>
						{m.cancel()}
					</Button>
				</div>
			</FieldGroup>
		</form>
	);
}

import { isFieldInvalid, TextField } from "@/components/form-fields";
import { useState } from "react";
import type { SharedDialogProps } from "@/hooks/use-shared-dialog";
import { useForm, useStore } from "@tanstack/react-form";
import { z } from "zod";
import { toast } from "@/components/ui/toast";
import { defineStepper } from "@stepperize/react";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { Field, FieldContent, FieldGroup, FieldLabel, FieldTitle } from "@/components/ui/field";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
	createNotification,
	type MessageTemplates,
	type NotificationResource,
	notificationResources,
	notificationEvents,
	type NotificationSubscription,
	type NotificationType,
	notificationTypes,
	validateMessageTemplate,
} from "@/lib/notifications";
import { ApiError } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import { cn, errorMessage } from "@/lib/utils";
import { WizardNavigation, WizardSteps } from "@/components/dialogs/wizard";
import {
	NotificationTypeIcon,
	notificationTypeLabel,
} from "@/components/notifications/notification-type";
import { ProviderFieldInput } from "@/components/notifications/provider-field";
import {
	notificationProviders,
	providerDefaults,
	type ProviderValues,
} from "@/components/notifications/providers";
import ErrorAlert from "@/components/alerts/error-alert";
import { SwitchRow } from "@/components/switch-row";
import { notificationResourceConfigs } from "@/lib/notification-resources";
import {
	NotificationSubscriptionFields,
	notificationSubscriptionSchema,
} from "./subscription-fields";
import {
	messageTemplatesSchema,
	NotificationMessageTemplateFields,
} from "./message-template-fields";
import { validateFields } from "@/lib/validate-fields";

const { Stepper } = defineStepper([
	{ id: "type" },
	{ id: "config" },
	{ id: "events" },
	{ id: "provider" },
]);

const commonSchema = z.object({
	name: z
		.string()
		.trim()
		.min(1, m.validationNotificationNameRequired())
		.max(128, m.validationNotificationNameMaxLength()),
	type: z.enum(notificationTypes),
	enabled: z.boolean(),
	subscription: notificationSubscriptionSchema,
	messageTemplates: messageTemplatesSchema,
});

const defaultSubscription: NotificationSubscription = {
	events: [...notificationEvents],
	allApplications: false,
	applicationIds: [],
	allAgents: false,
	agentIds: [],
	allRepositories: false,
	repositoryIds: [],
};

const notificationSchema = commonSchema
	.extend({ provider: z.custom<ProviderValues>() })
	.superRefine(({ type, provider }, ctx) => {
		for (const { name, required, validate } of notificationProviders[type].fields) {
			const value = provider[name];
			if (typeof value === "boolean") {
				continue;
			}
			const trimmed = value.trim();
			const message = trimmed === "" && required ? required() : validate?.(trimmed, provider);
			if (message) {
				ctx.addIssue({ code: "custom", path: ["provider", name], message });
			}
		}
	});

type NotificationFormValues = z.infer<typeof notificationSchema>;

const defaultValues: NotificationFormValues = {
	name: "",
	type: "discord",
	enabled: true,
	subscription: defaultSubscription,
	messageTemplates: { applications: "", agents: "", repositories: "" },
	provider: providerDefaults,
};

// Checked before the wizard moves on, the last step is checked with the whole form when it is submitted.
const stepFields = {
	type: ["type"],
	config: ["name"],
	events: ["subscription", "messageTemplates"],
	provider: [],
} as const;

function useNotificationForm(
	onSubmit: (args: {
		value: NotificationFormValues;
		formApi: { reset: () => void };
	}) => Promise<void>,
) {
	return useForm({
		defaultValues,
		validators: { onSubmit: notificationSchema },
		onSubmit,
	});
}
type NotificationFormApi = ReturnType<typeof useNotificationForm>;

function NotificationTypeStepContent({ form }: { form: NotificationFormApi }) {
	return (
		<form.Field name="type">
			{(field) => (
				<>
					<p className="text-muted-foreground text-sm mb-4">
						{m.selectNotificationTypeDescription()}
					</p>
					<RadioGroup
						value={field.state.value}
						onValueChange={(value) => field.handleChange(value as NotificationType)}
						className="grid grid-cols-3 gap-3"
					>
						{notificationTypes.map((type) => {
							const inputId = `notification-type-${type}`;
							return (
								<FieldLabel
									key={type}
									htmlFor={inputId}
									className="cursor-pointer transition-colors"
								>
									<Field className="relative aspect-square items-center justify-center p-4 text-center">
										<RadioGroupItem value={type} id={inputId} className="hidden" />
										<FieldContent className="items-center justify-center gap-2">
											<NotificationTypeIcon type={type} className="h-10 w-10" />
											<FieldTitle className="justify-center text-base">
												{notificationTypeLabel(type)}
											</FieldTitle>
										</FieldContent>
									</Field>
								</FieldLabel>
							);
						})}
					</RadioGroup>
				</>
			)}
		</form.Field>
	);
}

function NotificationConfigStepContent({ form }: { form: NotificationFormApi }) {
	return (
		<FieldGroup>
			<form.Field name="name">
				{(field) => (
					<TextField
						field={field}
						label={m.name()}
						placeholder={m.notificationNamePlaceholder()}
						autoFocus
					/>
				)}
			</form.Field>

			<form.Field name="enabled">
				{(field) => (
					<SwitchRow
						label={m.enabled()}
						description={m.notificationEnabledDescription()}
						checked={field.state.value}
						onCheckedChange={field.handleChange}
					/>
				)}
			</form.Field>
		</FieldGroup>
	);
}

async function checkMessageTemplates(templates: MessageTemplates) {
	const results = await Promise.all(
		notificationResources.map(async (resource) => {
			const template = templates[resource].trim();
			if (!template) {
				return undefined;
			}
			try {
				await validateMessageTemplate(resource, template);
			} catch (err) {
				if (err instanceof ApiError && err.status === 400) {
					return { message: `${notificationResourceConfigs[resource].title()}: ${err.message}` };
				}
			}
			return undefined;
		}),
	);
	return results.find((result) => result !== undefined);
}

// The form reports the errors of nested values on their own names, so the fields that hold them have
// to validate them as well.
function NotificationEventsStepContent({ form }: { form: NotificationFormApi }) {
	const [resource, setResource] = useState<NotificationResource>("applications");

	return (
		<div className="flex flex-col gap-1">
			<form.Field name="subscription" validators={{ onSubmit: notificationSubscriptionSchema }}>
				{(field) => (
					<NotificationSubscriptionFields
						value={field.state.value}
						onChange={field.handleChange}
						errors={field.state.meta.errors}
						resource={resource}
						onResourceChange={setResource}
					/>
				)}
			</form.Field>
			<form.Field
				name="messageTemplates"
				validators={{
					onSubmit: messageTemplatesSchema,
					onSubmitAsync: ({ value }) => checkMessageTemplates(value),
				}}
			>
				{(field) => (
					<NotificationMessageTemplateFields
						value={field.state.value}
						onChange={field.handleChange}
						onBlur={field.handleBlur}
						errors={field.state.meta.errors}
						resource={resource}
					/>
				)}
			</form.Field>
		</div>
	);
}

function NotificationProviderStepContent({
	form,
	error,
}: {
	form: NotificationFormApi;
	error: string | undefined;
}) {
	return (
		<>
			<NotificationProviderFields form={form} />
			<p className="text-sm text-muted-foreground">{m.notificationTestBeforeSaveNote()}</p>
			{error && <ErrorAlert title={m.failedSaveNotification()} error={error} />}
		</>
	);
}

function NotificationProviderFields({ form }: { form: NotificationFormApi }) {
	return (
		<form.Subscribe selector={(state) => state.values.type}>
			{(type) => {
				const { fields, note } = notificationProviders[type];
				return (
					<FieldGroup>
						{fields.map((config) => (
							<form.Field key={config.name} name={`provider.${config.name}`}>
								{(field) => (
									<ProviderFieldInput
										config={config}
										value={field.state.value}
										onChange={(value) => field.handleChange(value as never)}
										onBlur={field.handleBlur}
										errors={isFieldInvalid(field) ? field.state.meta.errors : []}
									/>
								)}
							</form.Field>
						))}
						{note && <p className="text-sm text-muted-foreground">{note()}</p>}
					</FieldGroup>
				);
			}}
		</form.Subscribe>
	);
}

export default function CreateNotificationDialog({
	open,
	onOpenChange: setOpen,
	finalFocus,
}: SharedDialogProps) {
	const [error, setError] = useState<string | undefined>();

	const form = useNotificationForm(async ({ value, formApi }) => {
		setError(undefined);
		try {
			await createNotification({
				name: value.name,
				type: value.type,
				config: notificationProviders[value.type].buildConfig(value.provider),
				enabled: value.enabled,
				subscription: value.subscription,
				messageTemplates: value.messageTemplates,
			});
			toast.add({ type: "success", title: m.notificationCreated() });
			setOpen(false);
			formApi.reset();
		} catch (err) {
			setError(errorMessage(err, m.failedSaveNotification()));
		}
	});
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	const handleClose = () => {
		setOpen(false);
		setError(undefined);
		form.reset();
	};

	async function handleNext(step: keyof typeof stepFields, advance: () => void) {
		if (await validateFields(form, stepFields[step])) {
			advance();
		}
	}

	return (
		<ResponsiveDialog
			open={open}
			onOpenChange={(next) => (next ? setOpen(true) : handleClose())}
			modal={false}
		>
			<ResponsiveDialogContent
				className="flex max-h-[90dvh] flex-col sm:max-w-106.25"
				finalFocus={finalFocus}
			>
				<ResponsiveDialogHeader>
					<ResponsiveDialogTitle>{m.addNotification()}</ResponsiveDialogTitle>
					<ResponsiveDialogDescription>
						{m.addNotificationDescription()}
					</ResponsiveDialogDescription>
				</ResponsiveDialogHeader>

				<form
					className="-m-1 min-h-0 min-w-0 flex-1 overflow-y-auto p-1"
					onSubmit={async (e) => {
						e.preventDefault();
						await form.handleSubmit();
					}}
				>
					<Stepper.Root key={String(open)} className="w-full space-y-6" orientation="horizontal">
						{(stepper) => (
							<>
								<WizardSteps
									Stepper={Stepper}
									currentIndex={stepper.index}
									labels={[
										m.columnType(),
										m.name(),
										m.notificationEvents(),
										m.notificationStepConnection(),
									]}
								/>

								{stepper.match({
									type: () => (
										<Stepper.Content
											step="type"
											render={(props) => (
												<div {...props}>
													<NotificationTypeStepContent form={form} />
												</div>
											)}
										/>
									),
									config: () => (
										<Stepper.Content
											step="config"
											render={(props) => (
												<div {...props} className={cn("space-y-4", props.className)}>
													<NotificationConfigStepContent form={form} />
												</div>
											)}
										/>
									),
									events: () => (
										<Stepper.Content
											step="events"
											render={(props) => (
												<div {...props} className={cn("space-y-4", props.className)}>
													<NotificationEventsStepContent form={form} />
												</div>
											)}
										/>
									),
									provider: () => (
										<Stepper.Content
											step="provider"
											render={(props) => (
												<div {...props} className={cn("space-y-4", props.className)}>
													<NotificationProviderStepContent form={form} error={error} />
												</div>
											)}
										/>
									),
								})}

								<WizardNavigation
									Stepper={Stepper}
									action={stepper.isLast ? "submit" : "next"}
									isFirst={stepper.isFirst}
									onNext={(advance) => void handleNext(stepper.current.id, advance)}
									onClose={handleClose}
									isSubmitting={isSubmitting}
									submitLabel={m.addNotification()}
								/>
							</>
						)}
					</Stepper.Root>
				</form>
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

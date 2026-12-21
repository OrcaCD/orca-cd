// oxlint-disable react/no-children-prop
import { WebhookIcon } from "lucide-react";
import { Fragment, useState } from "react";
import type { SharedDialogProps } from "@/hooks/use-shared-dialog";
import { useForm } from "@tanstack/react-form";
import { z } from "zod";
import { toast } from "@/components/ui/toast";
import { defineStepper } from "@stepperize/react";
import { Button } from "@/components/ui/button";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { Switch } from "@/components/ui/switch";
import {
	Field,
	FieldContent,
	FieldError,
	FieldGroup,
	FieldLabel,
	FieldTitle,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
	createNotification,
	getNotificationTypeIconPath,
	isHttpUrl,
	type MessageTemplates,
	type NotificationResource,
	normalizeNotificationSubscription,
	notificationResources,
	notificationEvents,
	type NotificationSubscription,
	type NotificationType,
	notificationTypes,
	validateMessageTemplate,
} from "@/lib/notifications";
import { ApiError } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";
import { NotificationInput } from "./notification-input";
import ErrorAlert from "../alerts/error-alert";
import {
	buildDiscordNotificationConfig,
	parseDiscordWebhookUrl,
} from "./discord-notification-builder";
import { buildSlackNotificationConfig, isValidSlackWebhookUrl } from "./slack-notification-builder";
import { buildTeamsNotificationConfig, isValidTeamsHost } from "./teams-notification-builder";
import {
	buildGotifyNotificationConfig,
	isValidGotifyAppToken,
	parseGotifyPriority,
} from "./gotify-notification-builder";
import {
	buildWebhookNotificationConfig,
	parseWebhookHeaders,
	WebhookHeadersField,
} from "./webhook-notification-builder";
import {
	buildEmailNotificationConfig,
	EmailToAddressesField,
	EmailUseTLSField,
	isValidEmailAddress,
	isValidSMTPHost,
	parseEmailToAddresses,
	parseSMTPPort,
} from "./email-notification-builder";
import {
	buildCustomNotificationConfig,
	CustomShoutrrrUrlField,
	isValidShoutrrrUrl,
} from "./custom-notification-builder";
import {
	NotificationSubscriptionFields,
	resourceConfigs,
	notificationSubscriptionSchema,
} from "./notification-subscription-fields";
import {
	emptyMessageTemplates,
	messageTemplatesSchema,
	NotificationMessageTemplateFields,
	trimMessageTemplates,
} from "./notification-message-template-fields";

type StepStatus = "previous" | "active" | "upcoming";

const { Stepper } = defineStepper([
	{ id: "type" },
	{ id: "config" },
	{ id: "events" },
	{ id: "provider" },
]);

const notificationBaseSchema = z.object({
	name: z
		.string()
		.trim()
		.min(1, m.validationNotificationNameRequired())
		.max(128, m.validationNotificationNameMaxLength()),
	type: z.enum(notificationTypes),
	discordWebhookUrl: z.string().trim(),
	discordBotName: z.string().trim(),
	discordAvatarUrl: z.string().trim(),
	discordThreadId: z.string().trim(),
	gotifyServerUrl: z.string().trim(),
	gotifyAppToken: z.string().trim(),
	gotifyPriority: z.string().trim(),
	gotifyCustomPath: z.string().trim(),
	slackWebhookUrl: z.string().trim(),
	emailSMTPHost: z.string().trim(),
	emailSMTPPort: z.string().trim(),
	emailUsername: z.string().trim(),
	emailPassword: z.string(),
	emailFromAddress: z.string().trim(),
	emailFromName: z.string().trim(),
	emailToAddresses: z.string(),
	emailUseTLS: z.boolean(),
	teamsHost: z.string().trim(),
	teamsTitle: z.string().trim(),
	webhookUrl: z.string().trim(),
	webhookHeaders: z.string(),
	customShoutrrrUrl: z.string().trim(),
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

const notificationSchema = notificationBaseSchema.superRefine((value, ctx) => {
	if (value.type === "discord") {
		if (value.discordWebhookUrl === "") {
			ctx.addIssue({
				code: "custom",
				path: ["discordWebhookUrl"],
				message: m.validationNotificationWebhookUrlRequired(),
			});
		} else if (!parseDiscordWebhookUrl(value.discordWebhookUrl)) {
			ctx.addIssue({
				code: "custom",
				path: ["discordWebhookUrl"],
				message: m.validationNotificationWebhookUrlInvalid(),
			});
		}

		if (value.discordAvatarUrl !== "" && !isHttpUrl(value.discordAvatarUrl)) {
			ctx.addIssue({
				code: "custom",
				path: ["discordAvatarUrl"],
				message: m.validationNotificationAvatarUrlInvalid(),
			});
		}

		if (value.discordThreadId !== "" && !/^\d+$/.test(value.discordThreadId)) {
			ctx.addIssue({
				code: "custom",
				path: ["discordThreadId"],
				message: m.validationNotificationThreadIdInvalid(),
			});
		}
	}

	if (value.type === "gotify") {
		if (value.gotifyServerUrl === "") {
			ctx.addIssue({
				code: "custom",
				path: ["gotifyServerUrl"],
				message: m.validationNotificationGotifyServerUrlRequired(),
			});
		} else if (!isHttpUrl(value.gotifyServerUrl)) {
			ctx.addIssue({
				code: "custom",
				path: ["gotifyServerUrl"],
				message: m.validationNotificationGotifyServerUrlInvalid(),
			});
		}

		if (value.gotifyAppToken === "") {
			ctx.addIssue({
				code: "custom",
				path: ["gotifyAppToken"],
				message: m.validationNotificationGotifyAppTokenRequired(),
			});
		} else if (!isValidGotifyAppToken(value.gotifyAppToken)) {
			ctx.addIssue({
				code: "custom",
				path: ["gotifyAppToken"],
				message: m.validationNotificationGotifyAppTokenInvalid(),
			});
		}

		if (parseGotifyPriority(value.gotifyPriority) === null) {
			ctx.addIssue({
				code: "custom",
				path: ["gotifyPriority"],
				message: m.validationNotificationGotifyPriorityInvalid(),
			});
		}
	}

	if (value.type === "slack") {
		if (value.slackWebhookUrl === "") {
			ctx.addIssue({
				code: "custom",
				path: ["slackWebhookUrl"],
				message: m.validationNotificationSlackWebhookUrlRequired(),
			});
		} else if (!isValidSlackWebhookUrl(value.slackWebhookUrl)) {
			ctx.addIssue({
				code: "custom",
				path: ["slackWebhookUrl"],
				message: m.validationNotificationSlackWebhookUrlInvalid(),
			});
		}
	}

	if (value.type === "email") {
		if (value.emailSMTPHost === "") {
			ctx.addIssue({
				code: "custom",
				path: ["emailSMTPHost"],
				message: m.validationNotificationEmailSMTPHostRequired(),
			});
		} else if (!isValidSMTPHost(value.emailSMTPHost)) {
			ctx.addIssue({
				code: "custom",
				path: ["emailSMTPHost"],
				message: m.validationNotificationEmailSMTPHostInvalid(),
			});
		}

		if (parseSMTPPort(value.emailSMTPPort) === null) {
			ctx.addIssue({
				code: "custom",
				path: ["emailSMTPPort"],
				message: m.validationNotificationEmailSMTPPortInvalid(),
			});
		}

		if (value.emailPassword !== "" && value.emailUsername === "") {
			ctx.addIssue({
				code: "custom",
				path: ["emailUsername"],
				message: m.validationNotificationEmailUsernameRequiredWithPassword(),
			});
		}

		if (value.emailFromAddress === "") {
			ctx.addIssue({
				code: "custom",
				path: ["emailFromAddress"],
				message: m.validationNotificationEmailFromAddressRequired(),
			});
		} else if (!isValidEmailAddress(value.emailFromAddress)) {
			ctx.addIssue({
				code: "custom",
				path: ["emailFromAddress"],
				message: m.validationNotificationEmailAddressInvalid(),
			});
		}

		if (value.emailToAddresses.trim() === "") {
			ctx.addIssue({
				code: "custom",
				path: ["emailToAddresses"],
				message: m.validationNotificationEmailToAddressesRequired(),
			});
		} else if (!parseEmailToAddresses(value.emailToAddresses)) {
			ctx.addIssue({
				code: "custom",
				path: ["emailToAddresses"],
				message: m.validationNotificationEmailToAddressesInvalid(),
			});
		}
	}

	if (value.type === "teams") {
		if (value.teamsHost === "") {
			ctx.addIssue({
				code: "custom",
				path: ["teamsHost"],
				message: m.validationNotificationTeamsHostRequired(),
			});
		} else if (!isValidTeamsHost(value.teamsHost)) {
			ctx.addIssue({
				code: "custom",
				path: ["teamsHost"],
				message: m.validationNotificationTeamsHostInvalid(),
			});
		}
	}

	if (value.type === "webhook") {
		if (value.webhookUrl === "") {
			ctx.addIssue({
				code: "custom",
				path: ["webhookUrl"],
				message: m.validationNotificationWebhookUrlRequired(),
			});
		} else if (!isHttpUrl(value.webhookUrl)) {
			ctx.addIssue({
				code: "custom",
				path: ["webhookUrl"],
				message: m.validationNotificationGenericWebhookUrlInvalid(),
			});
		}

		if (!parseWebhookHeaders(value.webhookHeaders)) {
			ctx.addIssue({
				code: "custom",
				path: ["webhookHeaders"],
				message: m.validationNotificationWebhookHeadersInvalid(),
			});
		}
	}

	if (value.type === "custom") {
		if (value.customShoutrrrUrl === "") {
			ctx.addIssue({
				code: "custom",
				path: ["customShoutrrrUrl"],
				message: m.validationNotificationShoutrrrUrlRequired(),
			});
		} else if (!isValidShoutrrrUrl(value.customShoutrrrUrl)) {
			ctx.addIssue({
				code: "custom",
				path: ["customShoutrrrUrl"],
				message: m.validationNotificationShoutrrrUrlInvalid(),
			});
		}
	}
});

type NotificationFormValues = z.infer<typeof notificationSchema>;

const notificationBuilders = {
	discord: {
		build: buildDiscordNotificationConfig,
		invalid: () => m.validationNotificationWebhookUrlInvalid(),
	},
	slack: {
		build: buildSlackNotificationConfig,
		invalid: () => m.validationNotificationSlackWebhookUrlInvalid(),
	},
	teams: {
		build: buildTeamsNotificationConfig,
		invalid: () => m.validationNotificationTeamsHostInvalid(),
	},
	gotify: {
		build: buildGotifyNotificationConfig,
		invalid: () => m.validationNotificationGotifyConfigInvalid(),
	},
	email: {
		build: buildEmailNotificationConfig,
		invalid: () => m.validationNotificationEmailConfigInvalid(),
	},
	webhook: {
		build: buildWebhookNotificationConfig,
		invalid: () => m.validationNotificationGenericWebhookUrlInvalid(),
	},
	custom: {
		build: buildCustomNotificationConfig,
		invalid: () => m.validationNotificationShoutrrrUrlInvalid(),
	},
} satisfies Record<
	NotificationType,
	{
		build: (values: NotificationFormValues) => string | null;
		invalid: () => string;
	}
>;

function buildNotificationConfig(value: NotificationFormValues): string {
	const builder = notificationBuilders[value.type];
	const config = builder.build(value);
	if (!config) {
		throw new Error(builder.invalid());
	}
	return config;
}

function useNotificationForm(onSubmit: (args: { value: NotificationFormValues }) => Promise<void>) {
	return useForm({
		defaultValues: {
			name: "",
			type: "discord" as NotificationType,
			discordWebhookUrl: "",
			discordBotName: "",
			discordAvatarUrl: "",
			discordThreadId: "",
			gotifyServerUrl: "",
			gotifyAppToken: "",
			gotifyPriority: "5",
			gotifyCustomPath: "",
			slackWebhookUrl: "",
			emailSMTPHost: "",
			emailSMTPPort: "587",
			emailUsername: "",
			emailPassword: "",
			emailFromAddress: "",
			emailFromName: "",
			emailToAddresses: "",
			emailUseTLS: true,
			teamsHost: "",
			teamsTitle: "",
			webhookUrl: "",
			webhookHeaders: "",
			customShoutrrrUrl: "",
			enabled: true,
			subscription: defaultSubscription,
			messageTemplates: emptyMessageTemplates,
		},
		validators: { onSubmit: notificationSchema },
		onSubmit,
	});
}
type NotificationFormApi = ReturnType<typeof useNotificationForm>;

const StepperTriggerWrapper = ({
	displayNumber,
	isInactive,
}: {
	displayNumber: number;
	isInactive: boolean;
}) => {
	return (
		<Stepper.Trigger
			render={(domProps) => (
				<Button
					className="rounded-full cursor-default"
					variant={isInactive ? "secondary" : "default"}
					size="icon"
					{...domProps}
					onClick={(e) => {
						e.preventDefault();
					}}
				>
					<Stepper.Indicator>{displayNumber}</Stepper.Indicator>
				</Button>
			)}
		/>
	);
};

const StepperSeparatorWithStatus = ({
	status,
	isLast,
}: {
	status: StepStatus;
	isLast: boolean;
}) => {
	if (isLast) {
		return null;
	}

	return (
		<hr
			aria-hidden
			data-orientation="horizontal"
			data-status={status}
			className="self-center bg-muted data-[status=previous]:bg-primary data-disabled:opacity-50 transition-[background-color,opacity] duration-300 ease-out data-[orientation=horizontal]:h-0.5 data-[orientation=horizontal]:min-w-4 data-[orientation=horizontal]:flex-1"
		/>
	);
};

function NotificationTypeStepContent({ form }: { form: NotificationFormApi }) {
	return (
		<form.Field name="type" validators={{ onSubmit: notificationBaseSchema.shape.type }}>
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
							const label = type.charAt(0).toUpperCase() + type.slice(1);
							return (
								<FieldLabel
									key={type}
									htmlFor={inputId}
									className="cursor-pointer transition-colors"
								>
									<Field className="relative aspect-square items-center justify-center p-4 text-center">
										<RadioGroupItem value={type} id={inputId} className="hidden" />
										<FieldContent className="items-center justify-center gap-2">
											{type === "webhook" ? (
												<WebhookIcon className="h-10 w-10" />
											) : (
												<img
													src={getNotificationTypeIconPath(type)}
													alt={label}
													className="h-10 w-10"
												/>
											)}
											<FieldTitle className="justify-center text-base">{label}</FieldTitle>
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
			<form.Field name="name" validators={{ onSubmit: notificationBaseSchema.shape.name }}>
				{(field) => {
					const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;

					return (
						<Field data-invalid={isInvalid}>
							<Label htmlFor={field.name}>{m.name()}</Label>
							<Input
								id={field.name}
								value={field.state.value}
								onBlur={field.handleBlur}
								onChange={(event) => field.handleChange(event.target.value)}
								placeholder={m.notificationNamePlaceholder()}
								autoFocus
							/>
							{isInvalid && <FieldError errors={field.state.meta.errors} />}
						</Field>
					);
				}}
			</form.Field>

			<form.Field name="enabled">
				{(field) => (
					<div className="flex items-center justify-between rounded-md border p-3 gap-4">
						<div>
							<p className="text-sm font-medium">{m.enabled()}</p>
							<p className="text-xs text-muted-foreground">{m.notificationEnabledDescription()}</p>
						</div>
						<Switch checked={field.state.value} onCheckedChange={field.handleChange} />
					</div>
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
					return { message: `${resourceConfigs[resource].title()}: ${err.message}` };
				}
			}
			return undefined;
		}),
	);
	return results.find((result) => result !== undefined);
}

function NotificationEventsStepContent({ form }: { form: NotificationFormApi }) {
	const [resource, setResource] = useState<NotificationResource>("applications");

	return (
		<div className="flex flex-col gap-1">
			<form.Field
				name="subscription"
				validators={{ onSubmit: notificationBaseSchema.shape.subscription }}
			>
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
					onSubmit: notificationBaseSchema.shape.messageTemplates,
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
			{error && <ErrorAlert title={m.failedSaveNotification()} description={error} />}
		</>
	);
}

function NotificationProviderFields({ form }: { form: NotificationFormApi }) {
	return (
		<form.Subscribe selector={(state) => state.values.type}>
			{(type) => {
				if (type === "discord") {
					return (
						<FieldGroup>
							<form.Field
								name="discordWebhookUrl"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.webhookUrl()}
										type="url"
										placeholder={m.notificationWebhookUrlPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="discordBotName"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.notificationBotName()}
										optional
										placeholder={m.notificationBotNamePlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="discordAvatarUrl"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.notificationAvatarUrl()}
										optional
										type="url"
										placeholder={m.notificationAvatarUrlPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="discordThreadId"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.notificationThreadId()}
										optional
										inputMode="numeric"
										placeholder={m.notificationThreadIdPlaceholder()}
									/>
								)}
							/>
						</FieldGroup>
					);
				}

				if (type === "gotify") {
					return (
						<FieldGroup>
							<form.Field
								name="gotifyServerUrl"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.serverUrl()}
										type="url"
										placeholder={m.notificationGotifyServerUrlPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="gotifyAppToken"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.appToken()}
										type="password"
										placeholder={m.notificationGotifyAppTokenPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="gotifyPriority"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.priority()}
										type="number"
										min={-2}
										max={10}
										step={1}
										placeholder="5"
									/>
								)}
							/>

							<form.Field
								name="gotifyCustomPath"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.customPath()}
										optional
										placeholder={m.notificationGotifyCustomPathPlaceholder()}
									/>
								)}
							/>
						</FieldGroup>
					);
				}

				if (type === "slack") {
					return (
						<FieldGroup>
							<form.Field
								name="slackWebhookUrl"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.webhookUrl()}
										type="url"
										placeholder={m.notificationSlackWebhookUrlPlaceholder()}
									/>
								)}
							/>
							<p className="text-sm text-muted-foreground">
								{m.notificationSlackAppSettingsNote()}
							</p>
						</FieldGroup>
					);
				}

				if (type === "email") {
					return (
						<FieldGroup>
							<form.Field
								name="emailSMTPHost"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.smtpHost()}
										placeholder={m.notificationEmailSMTPHostPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="emailSMTPPort"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.smtpPort()}
										type="number"
										min={1}
										max={65535}
										step={1}
										placeholder="587"
									/>
								)}
							/>

							<form.Field
								name="emailUsername"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.smtpUsername()}
										optional
										placeholder={m.notificationEmailUsernamePlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="emailPassword"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.password()}
										optional
										type="password"
										placeholder={m.notificationEmailPasswordPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="emailFromAddress"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.fromAddress()}
										type="email"
										placeholder={m.notificationEmailFromAddressPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="emailFromName"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.fromName()}
										optional
										placeholder={m.notificationEmailFromNamePlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="emailToAddresses"
								children={(field) => <EmailToAddressesField field={field} />}
							/>

							<form.Field
								name="emailUseTLS"
								children={(field) => <EmailUseTLSField field={field} />}
							/>
						</FieldGroup>
					);
				}

				if (type === "teams") {
					return (
						<FieldGroup>
							<form.Field
								name="teamsHost"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.webhookUrl()}
										type="url"
										placeholder={m.notificationTeamsHostPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="teamsTitle"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.title()}
										optional
										placeholder={m.notificationTeamsTitlePlaceholder()}
									/>
								)}
							/>
						</FieldGroup>
					);
				}

				if (type === "webhook") {
					return (
						<FieldGroup>
							<form.Field
								name="webhookUrl"
								children={(field) => (
									<NotificationInput
										field={field}
										label={m.webhookUrl()}
										type="url"
										placeholder={m.notificationGenericWebhookUrlPlaceholder()}
									/>
								)}
							/>

							<form.Field
								name="webhookHeaders"
								children={(field) => <WebhookHeadersField field={field} />}
							/>
						</FieldGroup>
					);
				}

				if (type === "custom") {
					return (
						<FieldGroup>
							<form.Field
								name="customShoutrrrUrl"
								children={(field) => <CustomShoutrrrUrlField field={field} />}
							/>
						</FieldGroup>
					);
				}

				return null;
			}}
		</form.Subscribe>
	);
}

function StepperNavigation({
	stepper,
	onNext,
	handleClose,
	isSubmitting,
}: {
	stepper: { index: number; id: string; isLast: boolean };
	onNext: (stepId: string, advance: () => void) => void;
	handleClose: () => void;
	isSubmitting: boolean;
}) {
	const isAtFirstVisibleStep = stepper.index === 0;

	return (
		<div className="flex flex-wrap items-center justify-between gap-2 pt-2">
			<Button type="button" variant="outline" disabled={isSubmitting} onClick={handleClose}>
				{m.cancel()}
			</Button>
			<div className="flex flex-wrap gap-2">
				{!isAtFirstVisibleStep && (
					<Stepper.Prev
						render={(domProps) => (
							<Button type="button" variant="outline" disabled={isSubmitting} {...domProps}>
								{m.previous()}
							</Button>
						)}
					/>
				)}
				{stepper.isLast ? (
					<Button type="submit" disabled={isSubmitting}>
						{isSubmitting ? m.savingDots() : m.addNotification()}
					</Button>
				) : (
					<Stepper.Next
						render={(domProps) => (
							<Button
								{...domProps}
								type="button"
								disabled={isSubmitting || domProps.disabled}
								onClick={(e) => onNext(stepper.id, () => domProps.onClick?.(e))}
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

export default function CreateNotificationDialog({
	open,
	onOpenChange: setOpen,
	finalFocus,
}: SharedDialogProps) {
	const [isSubmitting, setIsSubmitting] = useState(false);
	const [error, setError] = useState<string | undefined>();

	const form = useNotificationForm(handleSubmit);

	async function handleSubmit({ value }: { value: NotificationFormValues }) {
		setIsSubmitting(true);
		setError(undefined);
		try {
			const payload = {
				name: value.name,
				type: value.type,
				config: buildNotificationConfig(value),
				enabled: value.enabled,
				...normalizeNotificationSubscription(value.subscription),
				messageTemplates: trimMessageTemplates(value.messageTemplates),
			};

			await createNotification(payload);
			toast.add({ type: "success", title: m.notificationCreated() });

			setOpen(false);
			form.reset();
		} catch (err) {
			setError(err instanceof Error ? err.message : m.failedSaveNotification());
		} finally {
			setIsSubmitting(false);
		}
	}

	const handleClose = () => {
		setOpen(false);
		setError(undefined);
		form.reset();
	};

	async function handleNext(stepId: string, advance: () => void) {
		const stepFields: Partial<Record<string, keyof NotificationFormValues>> = {
			type: "type",
			config: "name",
			events: "subscription",
		};
		const field = stepFields[stepId];
		if (field) {
			const errors = await form.validateField(field, "submit");
			if (errors.length) {
				return;
			}
		}
		if (stepId === "events") {
			const errors = await form.validateField("messageTemplates", "submit");
			if (errors.length) {
				return;
			}
		}

		advance();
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
						{(stepper) => {
							const allSteps = stepper.steps;
							const currentIndex = stepper.index;

							return (
								<>
									<Stepper.List className="flex list-none gap-2 flex-row items-center justify-between">
										{allSteps.map((stepData, displayIndex) => {
											const status: StepStatus =
												displayIndex < currentIndex
													? "previous"
													: displayIndex === currentIndex
														? "active"
														: "upcoming";
											const isLast = displayIndex === allSteps.length - 1;

											return (
												<Fragment key={stepData.id}>
													<Stepper.Item
														step={stepData.id}
														className="group peer relative flex shrink-0 items-center gap-2"
													>
														<StepperTriggerWrapper
															displayNumber={displayIndex + 1}
															isInactive={status === "upcoming"}
														/>
													</Stepper.Item>
													<StepperSeparatorWithStatus status={status} isLast={isLast} />
												</Fragment>
											);
										})}
									</Stepper.List>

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

									<StepperNavigation
										stepper={{
											index: stepper.index,
											id: stepper.current.id,
											isLast: stepper.isLast,
										}}
										onNext={handleNext}
										handleClose={handleClose}
										isSubmitting={isSubmitting}
									/>
								</>
							);
						}}
					</Stepper.Root>
				</form>
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

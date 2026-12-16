// oxlint-disable react/no-children-prop
import { useForm } from "@tanstack/react-form";
import { Pencil } from "lucide-react";
import { useState } from "react";
import { mutate } from "swr";
import { toast } from "@/components/ui/toast";
import { z } from "zod";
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
import { FieldGroup } from "@/components/ui/field";
import { Switch } from "@/components/ui/switch";
import {
	normalizeNotificationSubscription,
	type Notification,
	type NotificationResource,
	testNotification,
	updateNotification,
} from "@/lib/notifications";
import { API_BASE } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import {
	NotificationSubscriptionFields,
	notificationSubscriptionSchema,
} from "./notification-subscription-fields";
import {
	messageTemplatesSchema,
	NotificationMessageTemplateFields,
	trimMessageTemplates,
} from "./notification-message-template-fields";

const notificationSettingsSchema = z.object({
	enabled: z.boolean(),
	subscription: notificationSubscriptionSchema,
	messageTemplates: messageTemplatesSchema,
});

function notificationFormValues(notification: Notification) {
	return {
		enabled: notification.enabled,
		subscription: {
			events: notification.events,
			allApplications: notification.allApplications,
			applicationIds: notification.applicationIds,
			allAgents: notification.allAgents,
			agentIds: notification.agentIds,
			allRepositories: notification.allRepositories,
			repositoryIds: notification.repositoryIds,
		},
		messageTemplates: notification.messageTemplates,
	};
}

export default function UpdateNotificationDialog({
	notification,
	asDropdownItem = false,
}: {
	notification: Notification;
	asDropdownItem?: boolean;
}) {
	const [open, setOpen] = useState(false);
	const [isLoading, setIsLoading] = useState(false);
	const [isTesting, setIsTesting] = useState(false);
	const [resource, setResource] = useState<NotificationResource>("applications");

	const form = useForm({
		defaultValues: notificationFormValues(notification),
		validators: { onSubmit: notificationSettingsSchema },
		onSubmit: async ({ value }) => {
			setIsLoading(true);
			try {
				await updateNotification(notification.id, {
					enabled: value.enabled,
					...normalizeNotificationSubscription(value.subscription),
					messageTemplates: trimMessageTemplates(value.messageTemplates),
				});
				await mutate(`${API_BASE}/notifications`);
				toast.add({ type: "success", title: m.notificationUpdated() });
				setOpen(false);
			} catch (err) {
				toast.add({
					type: "error",
					title: err instanceof Error ? err.message : m.failedSaveNotification(),
				});
			} finally {
				setIsLoading(false);
			}
		},
	});

	const handleTestTemplate = async (resource: NotificationResource, messageTemplate: string) => {
		const errors = await form.validateField("messageTemplates", "submit");
		if (errors.length) {
			return;
		}
		setIsTesting(true);
		try {
			await testNotification(notification.id, { resource, messageTemplate });
			toast.add({ type: "success", title: m.testNotificationSent() });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedSendTestNotification(),
			});
		} finally {
			setIsTesting(false);
		}
	};

	const handleOpen = () => {
		form.reset(notificationFormValues(notification));
		setResource("applications");
		setOpen(true);
	};

	const handleClose = () => {
		setOpen(false);
	};

	return (
		<ResponsiveDialog open={open} onOpenChange={(next) => (next ? handleOpen() : handleClose())}>
			<ResponsiveDialogTrigger
				nativeButton={!asDropdownItem}
				render={
					asDropdownItem ? (
						<DropdownMenuItem onSelect={(event) => event.preventDefault()}>
							<Pencil className="h-4 w-4" />
							{m.edit()}
						</DropdownMenuItem>
					) : (
						<Button variant="ghost" size="icon">
							<Pencil className="h-4 w-4" />
							<span className="sr-only">{m.editNotification()}</span>
						</Button>
					)
				}
			></ResponsiveDialogTrigger>
			<ResponsiveDialogContent className="flex max-h-[90dvh] flex-col sm:max-w-lg">
				<ResponsiveDialogHeader>
					<ResponsiveDialogTitle>{m.editNotification()}</ResponsiveDialogTitle>
					<ResponsiveDialogDescription>
						{m.editNotificationDescription()}
					</ResponsiveDialogDescription>
				</ResponsiveDialogHeader>
				<form
					className="-m-1 min-h-0 min-w-0 flex-1 overflow-y-auto p-1"
					onSubmit={async (event) => {
						event.preventDefault();
						await form.handleSubmit();
					}}
				>
					<FieldGroup>
						<form.Field
							name="enabled"
							children={(field) => (
								<div className="flex items-center justify-between gap-4 rounded-md border p-3">
									<div>
										<p className="text-sm font-medium">{m.enabled()}</p>
										<p className="text-xs text-muted-foreground">
											{m.notificationEnabledDescription()}
										</p>
									</div>
									<Switch checked={field.state.value} onCheckedChange={field.handleChange} />
								</div>
							)}
						/>

						<div className="flex flex-col gap-1">
							<form.Field
								name="subscription"
								validators={{ onSubmit: notificationSubscriptionSchema }}
								children={(field) => (
									<NotificationSubscriptionFields
										value={field.state.value}
										onChange={field.handleChange}
										errors={field.state.meta.errors}
										modal={false}
										resource={resource}
										onResourceChange={setResource}
									/>
								)}
							/>

							<form.Field
								name="messageTemplates"
								validators={{ onSubmit: messageTemplatesSchema }}
								children={(field) => (
									<NotificationMessageTemplateFields
										value={field.state.value}
										onChange={field.handleChange}
										onBlur={field.handleBlur}
										errors={field.state.meta.errors}
										onTest={handleTestTemplate}
										isTesting={isTesting || isLoading}
										resource={resource}
									/>
								)}
							/>
						</div>

						<div className="flex flex-wrap gap-2 pt-2">
							<Button type="submit" disabled={isLoading}>
								{isLoading ? m.savingDots() : m.saveChanges()}
							</Button>
							<Button type="button" variant="outline" onClick={handleClose} disabled={isLoading}>
								{m.cancel()}
							</Button>
						</div>
					</FieldGroup>
				</form>
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

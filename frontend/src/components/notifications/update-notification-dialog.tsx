import { useForm, useStore } from "@tanstack/react-form";
import { Pencil } from "lucide-react";
import { useState } from "react";
import { toast } from "@/components/ui/toast";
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
import {
	type Notification,
	type NotificationResource,
	refreshNotifications,
	testNotification,
	updateNotification,
} from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import {
	NotificationSubscriptionFields,
	notificationSubscriptionSchema,
} from "./subscription-fields";
import {
	messageTemplatesSchema,
	NotificationMessageTemplateFields,
} from "./message-template-fields";
import { toastError } from "@/components/toast-error";
import { SwitchRow } from "@/components/switch-row";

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

export default function UpdateNotificationDialog({ notification }: { notification: Notification }) {
	const [open, setOpen] = useState(false);
	const [isTesting, setIsTesting] = useState(false);
	const [resource, setResource] = useState<NotificationResource>("applications");

	const form = useForm({
		defaultValues: notificationFormValues(notification),
		onSubmit: async ({ value }) => {
			try {
				await updateNotification(notification.id, value);
				await refreshNotifications();
				toast.add({ type: "success", title: m.notificationUpdated() });
				setOpen(false);
			} catch (err) {
				toastError(err, m.failedSaveNotification());
			}
		},
	});

	const isLoading = useStore(form.store, (state) => state.isSubmitting);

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
			toastError(err, m.failedSendTestNotification());
		} finally {
			setIsTesting(false);
		}
	};

	const handleOpen = () => {
		form.reset(notificationFormValues(notification));
		setResource("applications");
		setOpen(true);
	};

	return (
		<ResponsiveDialog open={open} onOpenChange={(next) => (next ? handleOpen() : setOpen(false))}>
			<ResponsiveDialogTrigger
				nativeButton={false}
				render={
					<DropdownMenuItem>
						<Pencil className="h-4 w-4" />
						{m.edit()}
					</DropdownMenuItem>
				}
			/>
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

						<div className="flex flex-col gap-1">
							<form.Field
								name="subscription"
								validators={{ onSubmit: notificationSubscriptionSchema }}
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

							<form.Field name="messageTemplates" validators={{ onSubmit: messageTemplatesSchema }}>
								{(field) => (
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
							</form.Field>
						</div>

						<div className="flex flex-wrap gap-2 pt-2">
							<Button type="submit" disabled={isLoading}>
								{isLoading ? m.savingDots() : m.saveChanges()}
							</Button>
							<Button
								type="button"
								variant="outline"
								onClick={() => setOpen(false)}
								disabled={isLoading}
							>
								{m.cancel()}
							</Button>
						</div>
					</FieldGroup>
				</form>
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

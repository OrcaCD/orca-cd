import { createFileRoute, Link } from "@tanstack/react-router";
import { useForm, useStore } from "@tanstack/react-form";
import { ArrowRight, Bell, Info, WebhookIcon } from "lucide-react";
import { useState } from "react";
import z from "zod";
import { CardStackSkeleton } from "@/components/resources/collection-states";
import ErrorAlert from "@/components/alerts/error-alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { Switch } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { useFetch } from "@/lib/api";
import {
	isManaged,
	updateRollbackSettings,
	type Application,
	type ManagedSetting,
} from "@/lib/applications";
import { ManagedSettingHint } from "@/components/applications/managed-setting-hint";
import {
	getNotificationTypeIconPath,
	type Notification,
	type NotificationEvent,
} from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";

export const Route = createFileRoute("/_authenticated/applications/$id/settings/rollback")({
	component: RollbackSettingsPage,
	head: () => ({
		meta: [
			{
				title: `${m.navApplications()} - ${m.rollbackSettingsTitle()}`,
			},
		],
	}),
});

const healthTimeoutMinutes = z.number().int().min(1).max(60);

const rollbackSchema = z
	.object({
		enabled: z.boolean(),
		onDeployFailure: z.boolean(),
		onUnhealthy: z.boolean(),
		healthTimeoutMinutes: z.number(),
		pauseAutoSync: z.boolean(),
	})
	.superRefine((value, ctx) => {
		if (value.enabled && !value.onDeployFailure && !value.onUnhealthy) {
			ctx.addIssue({
				code: "custom",
				path: ["onUnhealthy"],
				message: m.validationRollbackTrigger(),
			});
		}
		// The timeout is hidden, and not used, unless unhealthy deployments roll back.
		if (
			value.enabled &&
			value.onUnhealthy &&
			!healthTimeoutMinutes.safeParse(value.healthTimeoutMinutes).success
		) {
			ctx.addIssue({
				code: "custom",
				path: ["healthTimeoutMinutes"],
				message: m.validationRollbackTimeout(),
			});
		}
	});

// healthTimeoutSeconds converts the minutes of the form back to seconds. A
// timeout set to whole seconds through the API stays as it is unless edited,
// and so does a hidden invalid value.
function healthTimeoutSeconds(minutes: number, previousSeconds: number): number {
	if (
		minutes === Math.round(previousSeconds / 60) ||
		!healthTimeoutMinutes.safeParse(minutes).success
	) {
		return previousSeconds;
	}
	return minutes * 60;
}

const rollbackEvents: NotificationEvent[] = [
	"application.rollback.succeeded",
	"application.rollback.failed",
];

function notifiesAboutRollbacks(notification: Notification, applicationId: string): boolean {
	return (
		notification.enabled &&
		notification.events.some((event) => rollbackEvents.includes(event)) &&
		(notification.allApplications || notification.applicationIds.includes(applicationId))
	);
}

function RollbackSettingsPage() {
	const { id } = Route.useParams();
	const {
		data: application,
		mutate: mutateApplication,
		error: applicationError,
	} = useFetch<Application>(`/applications/${id}`);
	const { data: notifications } = useFetch<Notification[]>("/notifications");
	const [isSubmitting, setIsSubmitting] = useState(false);
	const { can, canAny } = usePermissions();
	const canUpdate = can("application", "update", id);
	const managed = (setting: ManagedSetting) => isManaged(application, setting);

	const settings = application?.rollback;
	const form = useForm({
		defaultValues: {
			enabled: settings?.enabled ?? false,
			onDeployFailure: settings?.onDeployFailure ?? true,
			onUnhealthy: settings?.onUnhealthy ?? true,
			healthTimeoutMinutes: Math.round((settings?.healthTimeoutSeconds ?? 300) / 60),
			pauseAutoSync: settings?.pauseAutoSync ?? true,
		},
		validators: {
			onSubmit: rollbackSchema,
		},
		onSubmit: async ({ value }) => {
			setIsSubmitting(true);
			try {
				const current = application!.rollback;
				// Managed settings send their current value, which a sync may have
				// changed after the form was opened.
				const pick = <T,>(setting: ManagedSetting, server: T, form: T) =>
					managed(setting) ? server : form;
				const updated = await updateRollbackSettings(id, {
					enabled: pick("rollback.enabled", current.enabled, value.enabled),
					onDeployFailure: pick(
						"rollback.onDeployFailure",
						current.onDeployFailure,
						value.onDeployFailure,
					),
					onUnhealthy: pick("rollback.onUnhealthy", current.onUnhealthy, value.onUnhealthy),
					healthTimeoutSeconds: pick(
						"rollback.healthTimeoutSeconds",
						current.healthTimeoutSeconds,
						healthTimeoutSeconds(value.healthTimeoutMinutes, current.healthTimeoutSeconds),
					),
					pauseAutoSync: pick("rollback.pauseAutoSync", current.pauseAutoSync, value.pauseAutoSync),
				});
				// Update the cache first, otherwise the form falls back to the stale defaults after the reset
				await mutateApplication(updated, { revalidate: false });
				form.reset(value);
				toast.add({ type: "success", title: m.applicationUpdated() });
			} catch (err) {
				toast.add({
					type: "error",
					title: err instanceof Error ? err.message : m.failedSaveApplication(),
				});
			} finally {
				setIsSubmitting(false);
			}
		},
	});

	const enabled = useStore(form.store, (state) => state.values.enabled);
	const onUnhealthy = useStore(form.store, (state) => state.values.onUnhealthy);
	const subscribed = notifications?.filter((notification) =>
		notifiesAboutRollbacks(notification, id),
	);

	if (applicationError) {
		return (
			<ErrorAlert
				title={m.somethingWentWrong()}
				description={(applicationError as Error).message}
			/>
		);
	}
	if (!application) {
		return <CardStackSkeleton label={m.loadingDots()} heights={["h-64", "h-48"]} />;
	}

	return (
		<div className="flex flex-col gap-6">
			<Card>
				<CardHeader>
					<CardTitle>{m.automaticRollback()}</CardTitle>
					<CardDescription>{m.automaticRollbackDescription()}</CardDescription>
				</CardHeader>
				<Separator />
				<CardContent>
					<form
						onSubmit={async (e) => {
							e.preventDefault();
							await form.handleSubmit();
						}}
					>
						<FieldGroup className="max-w-xl">
							<form.Field name="enabled">
								{(field) => (
									<Field>
										<div className="flex items-center gap-3">
											<Switch
												id={field.name}
												checked={field.state.value}
												onCheckedChange={(checked) => field.handleChange(checked)}
												disabled={!canUpdate || managed("rollback.enabled")}
											/>
											<FieldLabel htmlFor={field.name}>{m.automaticRollback()}</FieldLabel>
										</div>
										{managed("rollback.enabled") && <ManagedSettingHint />}
									</Field>
								)}
							</form.Field>

							{enabled ? (
								<>
									<div className="space-y-1">
										<h3 className="font-medium">{m.rollbackWhen()}</h3>
										<p className="text-muted-foreground text-xs">{m.rollbackWhenDescription()}</p>
									</div>
									<form.Field name="onDeployFailure">
										{(field) => (
											<CheckboxField
												id={field.name}
												checked={field.state.value}
												onChange={field.handleChange}
												disabled={!canUpdate}
												managed={managed("rollback.onDeployFailure")}
												label={m.rollbackOnDeployFailure()}
												description={m.rollbackOnDeployFailureDescription()}
											/>
										)}
									</form.Field>
									<form.Field name="onUnhealthy">
										{(field) => (
											<CheckboxField
												id={field.name}
												checked={field.state.value}
												onChange={field.handleChange}
												disabled={!canUpdate}
												managed={managed("rollback.onUnhealthy")}
												label={m.rollbackOnUnhealthy()}
												description={m.rollbackOnUnhealthyDescription()}
												errors={field.state.meta.errors}
											/>
										)}
									</form.Field>
									{onUnhealthy ? (
										<form.Field name="healthTimeoutMinutes">
											{(field) => {
												const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
												return (
													<Field data-invalid={isInvalid} className="pl-6">
														<div className="flex items-center gap-2">
															<Input
																id={field.name}
																type="number"
																min={1}
																max={60}
																className="w-24"
																aria-label={m.rollbackOnUnhealthy()}
																value={field.state.value}
																onBlur={field.handleBlur}
																onChange={(e) => field.handleChange(Number(e.target.value))}
																disabled={!canUpdate || managed("rollback.healthTimeoutSeconds")}
															/>
															<span className="text-sm text-muted-foreground">
																{m.rollbackMinutes()}
															</span>
														</div>
														{managed("rollback.healthTimeoutSeconds") && <ManagedSettingHint />}
														{isInvalid && <FieldError errors={field.state.meta.errors} />}
													</Field>
												);
											}}
										</form.Field>
									) : null}

									<div className="space-y-1">
										<h3 className="font-medium">{m.rollbackAfter()}</h3>
										<p className="text-muted-foreground text-xs">{m.rollbackAfterDescription()}</p>
									</div>
									<form.Field name="pauseAutoSync">
										{(field) => (
											<CheckboxField
												id={field.name}
												checked={field.state.value}
												onChange={field.handleChange}
												disabled={!canUpdate}
												managed={managed("rollback.pauseAutoSync")}
												label={m.rollbackPauseAutoSync()}
												description={m.rollbackPauseAutoSyncDescription()}
											/>
										)}
									</form.Field>
								</>
							) : null}

							<p className="flex items-center gap-2 text-xs text-muted-foreground">
								<Info className="size-3.5 shrink-0" />
								{m.rollbackVolumesNote()}
							</p>

							{canUpdate && (
								<div className="flex flex-wrap gap-2 pt-2">
									<Button type="submit" disabled={isSubmitting || !application}>
										{isSubmitting ? m.savingDots() : m.saveChanges()}
									</Button>
									<Button
										type="button"
										variant="outline"
										onClick={() => form.reset()}
										disabled={isSubmitting}
									>
										{m.cancel()}
									</Button>
								</div>
							)}
						</FieldGroup>
					</form>
				</CardContent>
			</Card>

			<Card>
				<CardHeader>
					<CardTitle className="flex items-center gap-2">
						<Bell className="h-5 w-5" />
						{m.rollbackNotify()}
					</CardTitle>
					<CardDescription>{m.rollbackNotifyDescription()}</CardDescription>
				</CardHeader>
				<Separator />
				<CardContent className="space-y-4">
					{subscribed && subscribed.length > 0 ? (
						<ul className="flex flex-wrap gap-2">
							{subscribed.map((notification) => (
								<li
									key={notification.id}
									className="flex items-center gap-2 rounded-md bg-muted px-3 py-1.5 text-sm"
								>
									{notification.type === "webhook" ? (
										<WebhookIcon className="size-4" />
									) : (
										<img
											src={getNotificationTypeIconPath(notification.type)}
											alt={m.notificationProviderAlt()}
											className="size-4"
										/>
									)}
									{notification.name}
								</li>
							))}
						</ul>
					) : subscribed ? (
						<p className="text-sm text-muted-foreground">{m.rollbackNotifyEmpty()}</p>
					) : null}
					{canAny("notification", "read") && (
						<Button
							variant="outline"
							size="sm"
							nativeButton={false}
							render={<Link to="/notifications" />}
						>
							{m.manageNotifications()}
							<ArrowRight />
						</Button>
					)}
				</CardContent>
			</Card>
		</div>
	);
}

function CheckboxField({
	id,
	checked,
	onChange,
	label,
	description,
	disabled,
	managed,
	errors = [],
}: {
	id: string;
	checked: boolean;
	onChange: (checked: boolean) => void;
	disabled: boolean;
	managed: boolean;
	label: string;
	description: string;
	errors?: ({ message?: string } | undefined)[];
}) {
	return (
		<Field data-invalid={errors.length > 0}>
			<div className="flex items-start gap-2">
				<Checkbox
					id={id}
					checked={checked}
					disabled={disabled || managed}
					onCheckedChange={(value) => onChange(value === true)}
				/>
				<div className="space-y-1">
					<FieldLabel htmlFor={id}>{label}</FieldLabel>
					<p className="text-muted-foreground text-xs">{description}</p>
					{managed && <ManagedSettingHint />}
				</div>
			</div>
			{errors.length > 0 && <FieldError errors={errors} />}
		</Field>
	);
}

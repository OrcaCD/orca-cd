import { createFileRoute, Link } from "@tanstack/react-router";
import { useForm, useStore } from "@tanstack/react-form";
import { ArrowRight, Bell, Info } from "lucide-react";
import z from "zod";
import {
	ApplicationLoader,
	type LoadedApplicationProps,
} from "@/components/applications/application-loader";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Field, FieldError, FieldGroup } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { toast } from "@/components/ui/toast";
import {
	isManaged,
	updateRollbackSettings,
	type Application,
	type ManagedSetting,
} from "@/lib/applications";
import { ManagedSettingHint } from "@/components/applications/managed-setting-hint";
import { type Notification, type NotificationEvent, useNotifications } from "@/lib/notifications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { toastError } from "@/components/toast-error";
import { NotificationTypeIcon } from "@/components/notifications/notification-type";
import { CheckboxField, SwitchField } from "@/components/form-fields";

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

const validHealthTimeout = z.number().int().min(1).max(60);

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
			!validHealthTimeout.safeParse(value.healthTimeoutMinutes).success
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
		!validHealthTimeout.safeParse(minutes).success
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
	return (
		<ApplicationLoader id={id} heights={["h-64", "h-48"]}>
			{(props) => (
				<div className="flex flex-col gap-6">
					<RollbackForm {...props} />
					<RollbackNotifications applicationId={id} />
				</div>
			)}
		</ApplicationLoader>
	);
}

function toFormValues({ rollback }: Application) {
	return {
		enabled: rollback.enabled,
		onDeployFailure: rollback.onDeployFailure,
		onUnhealthy: rollback.onUnhealthy,
		healthTimeoutMinutes: Math.round(rollback.healthTimeoutSeconds / 60),
		pauseAutoSync: rollback.pauseAutoSync,
	};
}

function RollbackForm({ application, onUpdated }: LoadedApplicationProps) {
	const { can } = usePermissions();
	const canUpdate = can("application", "update", application.id);
	const managed = (setting: ManagedSetting) => isManaged(application, setting);

	const form = useForm({
		defaultValues: toFormValues(application),
		validators: {
			onSubmit: rollbackSchema,
		},
		onSubmit: async ({ value }) => {
			const { healthTimeoutMinutes, ...changes } = value;
			try {
				const updated = await updateRollbackSettings(application, {
					...changes,
					healthTimeoutSeconds: healthTimeoutSeconds(
						healthTimeoutMinutes,
						application.rollback.healthTimeoutSeconds,
					),
				});
				await onUpdated(updated);
				form.reset(toFormValues(updated));
				toast.add({ type: "success", title: m.applicationUpdated() });
			} catch (err) {
				toastError(err, m.failedSaveApplication());
			}
		},
	});

	const enabled = useStore(form.store, (state) => state.values.enabled);
	const onUnhealthy = useStore(form.store, (state) => state.values.onUnhealthy);
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	return (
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
								<SwitchField
									field={field}
									label={m.automaticRollback()}
									note={managed("rollback.enabled") && <ManagedSettingHint />}
									disabled={!canUpdate || managed("rollback.enabled")}
								/>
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
											field={field}
											label={m.rollbackOnDeployFailure()}
											hint={m.rollbackOnDeployFailureDescription()}
											note={managed("rollback.onDeployFailure") && <ManagedSettingHint />}
											disabled={!canUpdate || managed("rollback.onDeployFailure")}
										/>
									)}
								</form.Field>
								<form.Field name="onUnhealthy">
									{(field) => (
										<CheckboxField
											field={field}
											label={m.rollbackOnUnhealthy()}
											hint={m.rollbackOnUnhealthyDescription()}
											note={managed("rollback.onUnhealthy") && <ManagedSettingHint />}
											disabled={!canUpdate || managed("rollback.onUnhealthy")}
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
											field={field}
											label={m.rollbackPauseAutoSync()}
											hint={m.rollbackPauseAutoSyncDescription()}
											note={managed("rollback.pauseAutoSync") && <ManagedSettingHint />}
											disabled={!canUpdate || managed("rollback.pauseAutoSync")}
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
								<Button type="submit" disabled={isSubmitting}>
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
	);
}

function RollbackNotifications({ applicationId }: { applicationId: string }) {
	const { data: notifications } = useNotifications();
	const { canAny } = usePermissions();
	const subscribed = notifications?.filter((notification) =>
		notifiesAboutRollbacks(notification, applicationId),
	);

	return (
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
								<NotificationTypeIcon type={notification.type} className="size-4" />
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
	);
}

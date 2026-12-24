import { createFileRoute } from "@tanstack/react-router";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { Separator } from "@/components/ui/separator";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Webhook } from "lucide-react";
import {
	updateApplication,
	generateImageWebhook,
	isManaged,
	revokeImageWebhook,
	type Application,
} from "@/lib/applications";
import {
	defaultImagePollIntervalSeconds,
	imagePollingSchema,
	minImagePollIntervalSeconds,
} from "@/components/applications/application-form";
import {
	ApplicationLoader,
	type LoadedApplicationProps,
} from "@/components/applications/application-loader";
import { useToastAction } from "@/components/use-toast-action";
import { WebhookDocsLink } from "@/components/webhook-docs-link";
import { ManagedSettingHint } from "@/components/applications/managed-setting-hint";
import { useState } from "react";
import { useForm, useStore } from "@tanstack/react-form";
import { toast } from "@/components/ui/toast";
import { FieldGroup } from "@/components/ui/field";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import CopyValueDialog from "@/components/dialogs/copy-value-dialog";
import CopyButton from "@/components/copy-btn";
import { UpcomingUpdates } from "@/components/applications/updates/upcoming-updates";
import { toastError } from "@/components/toast-error";
import { NumberField, SwitchField } from "@/components/form-fields";

export const Route = createFileRoute("/_authenticated/applications/$id/settings/image-polling")({
	component: ImagePollingPage,
	head: () => ({
		meta: [
			{
				title: `${m.navApplications()} - ${m.settings()}`,
			},
		],
	}),
});

function ImagePollingPage() {
	const { id } = Route.useParams();
	return (
		<ApplicationLoader id={id} heights={["h-56", "h-64", "h-56"]}>
			{(props) => (
				<div className="flex flex-col gap-6">
					<ImagePollingForm {...props} />
					<UpcomingUpdates {...props} />
					<ImageWebhook application={props.application} />
				</div>
			)}
		</ApplicationLoader>
	);
}

function toFormValues(application: Application) {
	return {
		imagePollEnabled: application.imagePollEnabled,
		imagePollIntervalSeconds:
			application.imagePollIntervalSeconds || defaultImagePollIntervalSeconds,
	};
}

function ImagePollingForm({ application, onUpdated }: LoadedApplicationProps) {
	const { can } = usePermissions();
	const canUpdate = can("application", "update", application.id);

	const form = useForm({
		defaultValues: toFormValues(application),
		validators: {
			onSubmit: imagePollingSchema,
		},
		onSubmit: async ({ value }) => {
			try {
				const updated = await updateApplication(
					application,
					value.imagePollEnabled ? value : { imagePollEnabled: false },
				);
				await onUpdated(updated);
				form.reset(toFormValues(updated));
				toast.add({ type: "success", title: m.applicationUpdated() });
			} catch (err) {
				toastError(err, m.failedSaveApplication());
			}
		},
	});

	const imagePollEnabled = useStore(form.store, (state) => state.values.imagePollEnabled);
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	return (
		<Card>
			<CardHeader>
				<CardTitle>{m.imagePollSectionTitle()}</CardTitle>
			</CardHeader>
			<Separator />
			<CardContent>
				<form
					className="overflow-y-auto"
					onSubmit={async (e) => {
						e.preventDefault();
						await form.handleSubmit();
					}}
				>
					<FieldGroup className="max-w-xl">
						<form.Field name="imagePollEnabled">
							{(field) => (
								<SwitchField
									field={field}
									label={m.imagePollEnabled()}
									hint={m.imagePollEnabledDescription()}
									note={isManaged(application, "imagePollEnabled") && <ManagedSettingHint />}
									disabled={!canUpdate || isManaged(application, "imagePollEnabled")}
								/>
							)}
						</form.Field>
						{imagePollEnabled && (
							<form.Field name="imagePollIntervalSeconds">
								{(field) => (
									<NumberField
										field={field}
										label={m.imagePollIntervalSeconds()}
										hint={m.imagePollIntervalHint({ min: minImagePollIntervalSeconds })}
										note={
											isManaged(application, "imagePollIntervalSeconds") && <ManagedSettingHint />
										}
										min={minImagePollIntervalSeconds}
										disabled={!canUpdate || isManaged(application, "imagePollIntervalSeconds")}
									/>
								)}
							</form.Field>
						)}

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

function ImageWebhook({ application }: { application: Application }) {
	const { id } = application;
	const [secret, setSecret] = useState("");
	const [secretOpen, setSecretOpen] = useState(false);
	const { can } = usePermissions();
	const canUpdate = can("application", "update", id);
	// Anyone with the webhook can pull the images
	const canGenerate = canUpdate && can("application", "pull_images", id);

	async function handleGenerate() {
		try {
			const result = await generateImageWebhook(id);
			setSecret(result.secret);
			setSecretOpen(true);
		} catch (err) {
			toastError(err, m.failedGenerateWebhook());
		}
	}

	const revoke = useToastAction(() => revokeImageWebhook(id), {
		success: m.webhookRevoked(),
		error: m.failedRevokeWebhook(),
	});

	return (
		<>
			<Card>
				<CardHeader>
					<CardTitle>
						<div className="flex items-center gap-2">
							<Webhook className="h-5 w-5" />
							{m.imagePullWebhookSectionTitle()}
						</div>
					</CardTitle>
				</CardHeader>
				<Separator />
				<CardContent className="space-y-4">
					<p className="text-sm text-muted-foreground">{m.imagePullWebhookDescription()}</p>

					<WebhookDocsLink />

					{application.imageWebhookEnabled && application.imageWebhookUrl ? (
						<div className="space-y-1">
							<p className="text-xs font-medium">{m.imagePullWebhookUrl()}</p>
							<div className="flex items-center gap-1 rounded-md border bg-muted/50 px-3 py-1">
								<code className="flex-1 truncate font-mono text-sm">
									{application.imageWebhookUrl}
								</code>
								<CopyButton text={application.imageWebhookUrl} title={m.imagePullWebhookUrl()} />
							</div>
						</div>
					) : null}

					{canUpdate && (canGenerate || application.imageWebhookEnabled) && (
						<div className="flex items-center gap-2">
							{canGenerate && (
								<Button variant="outline" size="sm" onClick={handleGenerate}>
									{application.imageWebhookEnabled ? m.regenerateWebhook() : m.generateWebhook()}
								</Button>
							)}
							{application.imageWebhookEnabled && (
								<ConfirmationDialog
									onConfirm={revoke.run}
									description={m.revokeWebhookConfirmDescription()}
									triggerText={m.revokeWebhook()}
									triggerProps={{ variant: "destructive", size: "sm" }}
								/>
							)}
						</div>
					)}
				</CardContent>
			</Card>

			<CopyValueDialog
				open={secretOpen}
				onOpenChange={(nextOpen) => {
					setSecretOpen(nextOpen);
					if (!nextOpen) {
						setSecret("");
					}
				}}
				title={m.imagePullWebhookSecretModalTitle()}
				description={m.imagePullWebhookSecretModalDescription()}
				label={m.imagePullWebhookSecret()}
				value={secret}
				inputId={`app-pull-webhook-secret-${id}`}
				copyTitle={m.imagePullWebhookSecret()}
			/>
		</>
	);
}

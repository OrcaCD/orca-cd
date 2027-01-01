import { AdditionalFilesField } from "@/components/applications/additional-files-field";
import {
	applicationSchema,
	sourceListeners,
	useRepositorySource,
} from "@/components/applications/application-form";
import {
	ApplicationLoader,
	type LoadedApplicationProps,
} from "@/components/applications/application-loader";
import { ComposeFileField } from "@/components/applications/compose-file-field";
import { useDeployApplication } from "@/components/applications/use-deploy-application";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import {
	deleteApplication,
	isManaged,
	updateApplication,
	type Application,
} from "@/lib/applications";
import { ManagedSettingHint } from "@/components/applications/managed-setting-hint";
import { toast } from "@/components/ui/toast";
import { useForm, useStore } from "@tanstack/react-form";
import {
	Field,
	FieldContent,
	FieldDescription,
	FieldGroup,
	FieldLabel,
	FieldTitle,
} from "@/components/ui/field";
import { Switch } from "@/components/ui/switch";
import { useAgents } from "@/lib/agents";
import { useRepositories } from "@/lib/repositories";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { Separator } from "@/components/ui/separator";
import {
	Card,
	CardAction,
	CardContent,
	CardDescription,
	CardFooter,
	CardHeader,
	CardTitle,
} from "@/components/ui/card";
import LucideIconPicker, { type LucideIconName } from "@/components/lucide-icon-picker";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { AppWindow, GitBranch, Rocket, Trash2, TriangleAlert, type LucideIcon } from "lucide-react";
import { toastError } from "@/components/toast-error";
import { isFieldInvalid, SelectField, TextField, toOptions } from "@/components/form-fields";

export const Route = createFileRoute("/_authenticated/applications/$id/settings/general")({
	component: GeneralSettingsPage,
	head: () => ({
		meta: [
			{
				title: `${m.navApplications()} - ${m.settings()}`,
			},
		],
	}),
});

// Moving or renaming an application removes it from its agent, so it has to be deployed again
function affectsDeployment(previous: Application, updated: Application): boolean {
	return (
		previous.composeFile !== updated.composeFile ||
		previous.additionalFilePaths.length !== updated.additionalFilePaths.length ||
		previous.additionalFilePaths.some(
			(path, index) => path !== updated.additionalFilePaths[index],
		) ||
		previous.agentId !== updated.agentId ||
		previous.name !== updated.name
	);
}

function toFormValues(application: Application) {
	return {
		name: application.name,
		icon: application.icon,
		repositoryId: application.repositoryId,
		agentId: application.agentId,
		branch: application.branch,
		path: application.path,
		additionalFilePaths: application.additionalFilePaths,
		deleteOldImages: application.deleteOldImages,
		composeSettingsEnabled: application.composeSettingsEnabled,
	};
}

function GeneralSettingsPage() {
	const { id } = Route.useParams();
	return (
		<ApplicationLoader id={id} heights={["h-160", "h-20"]}>
			{(props) => <GeneralSettings {...props} />}
		</ApplicationLoader>
	);
}

function GeneralSettings({ application, onUpdated }: LoadedApplicationProps) {
	const { id } = application;
	const navigate = useNavigate();
	const { can } = usePermissions();
	const canUpdate = can("application", "update", id);
	const canDeploy = can("application", "deploy", id);
	// A new source or compose project replaces what is deployed
	const canChangeSource = canUpdate && canDeploy;
	const deploy = useDeployApplication(id);

	const { data: agents, isLoading: isAgentsLoading } = useAgents();
	const { data: repos, isLoading: isReposLoading } = useRepositories();

	const form = useForm({
		defaultValues: toFormValues(application),
		validators: {
			onSubmit: applicationSchema,
		},
		onSubmit: async ({ value }) => {
			try {
				const updated = await updateApplication(application, value);
				await onUpdated(updated);
				form.reset(toFormValues(updated));
				if (affectsDeployment(application, updated) && canDeploy) {
					const toastId = toast.add({
						type: "success",
						title: m.applicationUpdated(),
						description: m.applicationUpdatedDeployPrompt(),
						timeout: 0,
						actionProps: {
							children: m.deploy(),
							onClick: async () => {
								toast.close(toastId);
								await deploy.run();
							},
						},
					});
				} else {
					toast.add({ type: "success", title: m.applicationUpdated() });
				}
			} catch (err) {
				toastError(err, m.failedSaveApplication());
			}
		},
	});

	const name = useStore(form.store, (state) => state.values.name);
	const agentId = useStore(form.store, (state) => state.values.agentId);
	const movesDeployment = name.trim() !== application.name || agentId !== application.agentId;
	const repositoryId = useStore(form.store, (state) => state.values.repositoryId);
	const branch = useStore(form.store, (state) => state.values.branch);
	const composePath = useStore(form.store, (state) => state.values.path);
	const isPristine = useStore(form.store, (state) => state.isDefaultValue);
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);

	// Without read access to the repository, its branches and files can't be loaded
	const canReadRepository = can("repository", "read", repositoryId);
	const { branches, isBranchesLoading, fileSource } = useRepositorySource({
		repositoryId,
		branch,
		canListBranches: canReadRepository,
		canBrowseFiles: canReadRepository && canChangeSource,
	});

	// The current agent, repository and branch are shown even when the user can't read them
	const agentOptions = optionsWithCurrent(agents, application.agentId, application.agentName);
	const repositoryOptions = optionsWithCurrent(
		repos,
		application.repositoryId,
		application.repositoryName,
	);
	const branchOptions = (branches ?? (branch ? [branch] : [])).map((name) => ({
		label: name,
		value: name,
	}));

	async function deleteApp() {
		try {
			await deleteApplication(id);
			toast.add({
				type: "success",
				title: m.toastApplicationDeleted({ name: application.name }),
			});
			await navigate({ to: "/applications" });
		} catch (err) {
			toastError(err, m.toastDeleteApplicationFailed());
		}
	}

	return (
		<div className="flex flex-col gap-6">
			<Card>
				<CardHeader>
					<CardTitle>{m.general()}</CardTitle>
					<CardDescription>{m.editApplicationDescription()}</CardDescription>
				</CardHeader>
				<Separator />
				<form
					onSubmit={async (e) => {
						e.preventDefault();
						await form.handleSubmit();
					}}
				>
					<CardContent className="divide-y">
						<FormSection
							icon={AppWindow}
							title={m.applicationSettingsApplication()}
							description={m.applicationSettingsApplicationDescription()}
						>
							<div className="grid gap-5 sm:grid-cols-2">
								<form.Field name="name">
									{(field) => (
										<TextField
											field={field}
											label={m.name()}
											placeholder={m.applicationNamePlaceholder()}
											disabled={!canChangeSource}
										/>
									)}
								</form.Field>

								<form.Field name="icon">
									{(field) => (
										<Field>
											<FieldLabel>{m.icon()}</FieldLabel>
											<LucideIconPicker
												value={field.state.value as LucideIconName}
												onValueChange={field.handleChange}
												placeholder={m.selectIcon()}
												emptyMessage={m.noIconsFound()}
												disabled={!canUpdate || isManaged(application, "icon")}
											/>
											{isManaged(application, "icon") && <ManagedSettingHint />}
										</Field>
									)}
								</form.Field>
							</div>

							<form.Field name="agentId">
								{(field) => (
									<SelectField
										field={field}
										id="agent-select"
										label={m.columnAgent()}
										placeholder={m.selectAgent()}
										options={agentOptions}
										isLoading={isAgentsLoading}
										disabled={!canChangeSource}
									/>
								)}
							</form.Field>

							{movesDeployment && (
								<Alert variant="destructive">
									<TriangleAlert />
									<AlertDescription>{m.applicationRenameEnvWarning()}</AlertDescription>
								</Alert>
							)}
						</FormSection>

						<FormSection
							icon={GitBranch}
							title={m.applicationSettingsSource()}
							description={m.applicationSettingsSourceDescription()}
						>
							<div className="grid gap-5 sm:grid-cols-2">
								<form.Field
									name="repositoryId"
									listeners={{ onChange: sourceListeners.repositoryId }}
								>
									{(field) => (
										<SelectField
											field={field}
											id="repository-select"
											label={m.repository()}
											placeholder={m.selectRepository()}
											options={repositoryOptions}
											isLoading={isReposLoading}
											disabled={!canChangeSource}
										/>
									)}
								</form.Field>

								<form.Field name="branch" listeners={{ onChange: sourceListeners.branch }}>
									{(field) => (
										<SelectField
											field={field}
											id="branch-select"
											label={m.branch()}
											placeholder={repositoryId ? m.selectBranch() : m.selectRepositoryFirst()}
											options={branchOptions}
											isLoading={isBranchesLoading}
											loadingText={m.loadingBranchesDots()}
											disabled={!canChangeSource || !repositoryId || isBranchesLoading}
										/>
									)}
								</form.Field>
							</div>

							<form.Field name="path" listeners={{ onChange: sourceListeners.path }}>
								{(field) => (
									<ComposeFileField
										source={fileSource}
										value={field.state.value}
										invalid={isFieldInvalid(field)}
										errors={field.state.meta.errors}
										readOnly={!canChangeSource || !canReadRepository}
										onChange={field.handleChange}
									/>
								)}
							</form.Field>
							<form.Field name="additionalFilePaths">
								{(field) => (
									<AdditionalFilesField
										composePath={composePath}
										source={fileSource}
										value={field.state.value}
										onChange={field.handleChange}
										readOnly={!canChangeSource || !canReadRepository}
									/>
								)}
							</form.Field>
							<form.Field name="composeSettingsEnabled">
								{(field) => (
									<FieldLabel htmlFor={field.name}>
										<Field orientation="horizontal">
											<FieldContent>
												<FieldTitle>{m.composeSettings()}</FieldTitle>
												<FieldDescription>{m.composeSettingsDescription()}</FieldDescription>
												{application.composeSettingsDisabledByHub && (
													<FieldDescription>{m.composeSettingsDisabledByHub()}</FieldDescription>
												)}
											</FieldContent>
											<Switch
												id={field.name}
												checked={field.state.value && !application.composeSettingsDisabledByHub}
												onCheckedChange={(checked) => field.handleChange(checked)}
												disabled={!canUpdate || application.composeSettingsDisabledByHub}
											/>
										</Field>
									</FieldLabel>
								)}
							</form.Field>
						</FormSection>

						<FormSection
							icon={Rocket}
							title={m.applicationSettingsDeployment()}
							description={m.applicationSettingsDeploymentDescription()}
						>
							<form.Field name="deleteOldImages">
								{(field) => (
									<FieldLabel htmlFor={field.name}>
										<Field orientation="horizontal">
											<FieldContent>
												<FieldTitle>{m.deleteOldImages()}</FieldTitle>
												<FieldDescription>{m.deleteOldImagesDescription()}</FieldDescription>
												{isManaged(application, "deleteOldImages") && <ManagedSettingHint />}
											</FieldContent>
											<Switch
												id={field.name}
												checked={field.state.value}
												onCheckedChange={(checked) => field.handleChange(checked)}
												disabled={!canUpdate || isManaged(application, "deleteOldImages")}
											/>
										</Field>
									</FieldLabel>
								)}
							</form.Field>
						</FormSection>
					</CardContent>
					{canUpdate && (
						<CardFooter className="mt-(--card-spacing) justify-end gap-2">
							<Button
								type="button"
								variant="outline"
								onClick={() => form.reset()}
								disabled={isSubmitting || isPristine}
							>
								{m.cancel()}
							</Button>
							<Button type="submit" disabled={isSubmitting || isPristine}>
								{isSubmitting ? m.savingDots() : m.saveChanges()}
							</Button>
						</CardFooter>
					)}
				</form>
			</Card>

			{can("application", "delete", id) && (
				<Card className="ring-destructive/30">
					<CardHeader>
						<CardTitle className="text-destructive">{m.dangerZone()}</CardTitle>
						<CardDescription>{m.deleteApplicationHint()}</CardDescription>
						<CardAction className="self-center">
							<ConfirmationDialog
								onConfirm={deleteApp}
								triggerProps={{ variant: "destructive" }}
								triggerText={
									<>
										<Trash2 />
										{m.delete()}
									</>
								}
								description={m.deleteApplicationDescription()}
							/>
						</CardAction>
					</CardHeader>
				</Card>
			)}
		</div>
	);
}

function FormSection({
	icon: Icon,
	title,
	description,
	children,
}: {
	icon: LucideIcon;
	title: string;
	description: string;
	children: React.ReactNode;
}) {
	return (
		<section className="grid gap-x-10 gap-y-4 py-6 first:pt-2 last:pb-2 lg:grid-cols-[minmax(0,16rem)_minmax(0,1fr)]">
			<div className="flex flex-col gap-1">
				<h3 className="flex items-center gap-2 font-medium">
					<Icon className="size-4 text-muted-foreground" />
					{title}
				</h3>
				<p className="text-muted-foreground">{description}</p>
			</div>
			<FieldGroup className="max-w-2xl">{children}</FieldGroup>
		</section>
	);
}

function optionsWithCurrent(
	items: { id: string; name: string }[] | undefined,
	currentId: string,
	currentName: string,
) {
	const options = toOptions(items);
	if (!options.some((option) => option.value === currentId)) {
		options.push({ label: currentName, value: currentId });
	}
	return options;
}

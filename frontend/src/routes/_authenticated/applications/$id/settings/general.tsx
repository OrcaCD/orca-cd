import {
	AdditionalFilesField,
	additionalFileDestination,
} from "@/components/applications/additional-files-field";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import {
	deleteApplication,
	deployApplication,
	isManaged,
	updateApplication,
	withManagedValues,
	type Application,
} from "@/lib/applications";
import { ManagedSettingHint } from "@/components/applications/managed-setting-hint";
import { useMemo, useState } from "react";
import { toast } from "@/components/ui/toast";
import { useForm, useStore } from "@tanstack/react-form";
import {
	Field,
	FieldContent,
	FieldDescription,
	FieldError,
	FieldGroup,
	FieldLabel,
	FieldTitle,
} from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { useFetch } from "@/lib/api";
import type { Agent } from "@/lib/agents";
import { type Repository } from "@/lib/repositories";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { cn } from "@/lib/utils";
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
import {
	applicationSchema,
	buildFileTree,
	TreeNodeList,
	type RepositoryTreeEntry,
} from "@/components/dialogs/upsert-application";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import { Alert, AlertDescription } from "@/components/ui/alert";
import {
	AppWindow,
	FileCode,
	GitBranch,
	Rocket,
	Trash2,
	TriangleAlert,
	type LucideIcon,
} from "lucide-react";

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

async function deploy(id: string) {
	try {
		await deployApplication(id);
		toast.add({ type: "success", title: m.deploymentStarted() });
	} catch (err) {
		toast.add({
			type: "error",
			title: err instanceof Error ? err.message : m.failedDeployApplication(),
		});
	}
}

function GeneralSettingsPage() {
	const { id } = Route.useParams();
	const { data: application, mutate: mutateApplication } = useFetch<Application>(
		`/applications/${id}`,
	);

	const navigate = useNavigate();
	const { can } = usePermissions();
	const canUpdate = can("application", "update", id);
	// A new source or compose project replaces what is deployed
	const canChangeSource = canUpdate && can("application", "deploy", id);

	const [isSubmitting, setIsSubmitting] = useState(false);

	const { data: agents, isLoading: isAgentsLoading } = useFetch<Agent[]>("/agents");
	const { data: repos, isLoading: isReposLoading } = useFetch<Repository[]>("/repositories");

	const form = useForm({
		defaultValues: {
			name: application?.name ?? "",
			icon: application?.icon ?? "",
			repositoryId: application?.repositoryId ?? "",
			agentId: application?.agentId ?? "",
			branch: application?.branch ?? "",
			path: application?.path ?? "",
			additionalFilePaths: application?.additionalFilePaths ?? [],
			imagePollEnabled: application?.imagePollEnabled ?? false,
			imagePollIntervalSeconds: application?.imagePollIntervalSeconds || 120,
			deleteOldImages: application?.deleteOldImages ?? false,
			composeSettingsEnabled: application?.composeSettingsEnabled ?? true,
		},
		validators: {
			onSubmit: applicationSchema,
		},
		onSubmit: async ({ value }) => {
			const previous = application!;
			setIsSubmitting(true);
			try {
				const updated = await updateApplication(previous.id, withManagedValues(previous, value));
				// Update the cache first, otherwise the form falls back to the stale defaults after the reset
				await mutateApplication(updated, { revalidate: false });
				form.reset(value);
				if (affectsDeployment(previous, updated) && can("application", "deploy", id)) {
					const toastId = toast.add({
						type: "success",
						title: m.applicationUpdated(),
						description: m.applicationUpdatedDeployPrompt(),
						timeout: 0,
						actionProps: {
							children: m.deploy(),
							onClick: async () => {
								toast.close(toastId);
								await deploy(updated.id);
							},
						},
					});
				} else {
					toast.add({ type: "success", title: m.applicationUpdated() });
				}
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

	const name = useStore(form.store, (state) => state.values.name);
	const agentId = useStore(form.store, (state) => state.values.agentId);
	const movesDeployment =
		!!application && (name.trim() !== application.name || agentId !== application.agentId);
	const repositoryId = useStore(form.store, (state) => state.values.repositoryId);
	const branch = useStore(form.store, (state) => state.values.branch);
	const composePath = useStore(form.store, (state) => state.values.path);
	const isPristine = useStore(form.store, (state) => state.isDefaultValue);

	// Without read access to the repository, its branches and files can't be loaded
	const canReadRepository = !!repositoryId && can("repository", "read", repositoryId);
	const { data: branches, isLoading: isBranchesLoading } = useFetch<string[]>(
		canReadRepository ? `/repositories/${repositoryId}/branches` : null,
	);

	const { data: fileTreeEntries, isLoading: isFileTreeLoading } = useFetch<RepositoryTreeEntry[]>(
		branch && canChangeSource && canReadRepository
			? `/repositories/${repositoryId}/tree?branch=${encodeURIComponent(branch)}`
			: null,
	);

	// The current agent, repository and branch are shown even when the user can't read them
	const agentOptions = optionsWithCurrent(agents, application?.agentId, application?.agentName);
	const repositoryOptions = optionsWithCurrent(
		repos,
		application?.repositoryId,
		application?.repositoryName,
	);
	const branchOptions = branches ?? (branch ? [branch] : []);

	const fileTree = useMemo(() => {
		return buildFileTree(fileTreeEntries ?? []);
	}, [fileTreeEntries]);

	async function deleteApp() {
		try {
			await deleteApplication(id);
			toast.add({
				type: "success",
				title: m.toastApplicationDeleted({ name: application?.name ?? "" }),
			});
			await navigate({ to: "/applications" });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.toastDeleteApplicationFailed(),
			});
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
									{(field) => {
										const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
										return (
											<Field data-invalid={isInvalid}>
												<FieldLabel htmlFor={field.name}>{m.name()}</FieldLabel>
												<Input
													id={field.name}
													value={field.state.value}
													onBlur={field.handleBlur}
													onChange={(e) => field.handleChange(e.target.value)}
													placeholder={m.applicationNamePlaceholder()}
													aria-invalid={isInvalid}
													disabled={!canChangeSource}
												/>
												{isInvalid && <FieldError errors={field.state.meta.errors} />}
											</Field>
										);
									}}
								</form.Field>

								<form.Field name="icon" validators={{ onSubmit: applicationSchema.shape.icon }}>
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
								{(field) => {
									const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
									return (
										<Field data-invalid={isInvalid}>
											<FieldLabel htmlFor="agent-select">{m.columnAgent()}</FieldLabel>
											<Select
												name={field.name}
												value={field.state.value}
												onValueChange={(value) => {
													field.handleChange(value ?? "");
												}}
												disabled={!canChangeSource}
												items={agentOptions}
											>
												<SelectTrigger
													id="agent-select"
													aria-invalid={isInvalid}
													className="w-full"
												>
													<SelectValue placeholder={m.selectAgent()} />
												</SelectTrigger>
												<SelectContent>
													{isAgentsLoading ? (
														<div className="p-2">{m.loadingDots()}</div>
													) : (
														agentOptions.map((option) => (
															<SelectItem key={option.value} value={option.value}>
																{option.label}
															</SelectItem>
														))
													)}
												</SelectContent>
											</Select>
											{isInvalid && <FieldError errors={field.state.meta.errors} />}
										</Field>
									);
								}}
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
								<form.Field name="repositoryId">
									{(field) => {
										const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
										return (
											<Field data-invalid={isInvalid}>
												<FieldLabel htmlFor="repository-select">{m.repository()}</FieldLabel>
												<Select
													name={field.name}
													value={field.state.value}
													onValueChange={(value) => {
														field.handleChange(value ?? "");
														form.setFieldValue("branch", "");
														form.setFieldValue("path", "");
														form.setFieldValue("additionalFilePaths", []);
													}}
													disabled={!canChangeSource}
													items={repositoryOptions}
												>
													<SelectTrigger
														id="repository-select"
														aria-invalid={isInvalid}
														className="w-full"
													>
														<SelectValue placeholder={m.selectRepository()} />
													</SelectTrigger>
													<SelectContent>
														{isReposLoading ? (
															<div className="p-2">{m.loadingDots()}</div>
														) : (
															repositoryOptions.map((option) => (
																<SelectItem key={option.value} value={option.value}>
																	{option.label}
																</SelectItem>
															))
														)}
													</SelectContent>
												</Select>
												{isInvalid && <FieldError errors={field.state.meta.errors} />}
											</Field>
										);
									}}
								</form.Field>

								<form.Field name="branch">
									{(field) => {
										const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
										return (
											<Field data-invalid={isInvalid}>
												<FieldLabel htmlFor="branch-select">{m.branch()}</FieldLabel>
												<Select
													name={field.name}
													value={field.state.value}
													onValueChange={(value) => {
														field.handleChange(value ?? "");
														form.setFieldValue("path", "");
														form.setFieldValue("additionalFilePaths", []);
													}}
													disabled={!canChangeSource || !repositoryId || isBranchesLoading}
													items={branchOptions.map((branch) => ({
														label: branch,
														value: branch,
													}))}
												>
													<SelectTrigger
														id="branch-select"
														aria-invalid={isInvalid}
														className="w-full"
													>
														<SelectValue
															placeholder={
																repositoryId ? m.selectBranch() : m.selectRepositoryFirst()
															}
														/>
													</SelectTrigger>
													<SelectContent>
														{isBranchesLoading ? (
															<div className="p-2">{m.loadingBranchesDots()}</div>
														) : (
															branchOptions.map((branch) => (
																<SelectItem key={branch} value={branch}>
																	{branch}
																</SelectItem>
															))
														)}
													</SelectContent>
												</Select>
												{isInvalid && <FieldError errors={field.state.meta.errors} />}
											</Field>
										);
									}}
								</form.Field>
							</div>

							<form.Field name="path">
								{(field) => {
									const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
									return (
										<Field data-invalid={isInvalid}>
											<FieldLabel id="compose-file-label">{m.composeFile()}</FieldLabel>
											<div
												role="group"
												aria-labelledby="compose-file-label"
												aria-invalid={isInvalid}
												className="overflow-hidden rounded-lg border border-input aria-invalid:border-destructive"
											>
												<div
													className={cn(
														"flex min-w-0 items-center gap-2 bg-muted/50 px-3 py-2 font-mono text-xs",
														canChangeSource && "border-b",
													)}
												>
													<FileCode className="size-3.5 shrink-0 text-muted-foreground" />
													{field.state.value ? (
														<span className="truncate" title={field.state.value}>
															{field.state.value}
														</span>
													) : (
														<span className="truncate text-muted-foreground">
															{m.noComposeFileSelected()}
														</span>
													)}
												</div>
												{canChangeSource && (
													<div className="max-h-72 overflow-auto p-1">
														{!repositoryId ? (
															<TreePlaceholder>{m.selectRepositoryFirst()}</TreePlaceholder>
														) : !branch ? (
															<TreePlaceholder>{m.selectBranchFirst()}</TreePlaceholder>
														) : isFileTreeLoading ? (
															<TreePlaceholder>{m.loadingRepositoryTreeDots()}</TreePlaceholder>
														) : fileTree.length === 0 ? (
															<TreePlaceholder>{m.noFilesFoundInBranch()}</TreePlaceholder>
														) : (
															<div className="flex flex-col gap-0.5">
																<TreeNodeList
																	nodes={fileTree}
																	depth={0}
																	selectedPath={field.state.value}
																	onSelectPath={(path) => {
																		field.handleChange(path);
																		form.setFieldValue("additionalFilePaths", (files) =>
																			files.filter(
																				(file) => additionalFileDestination(path, file) !== null,
																			),
																		);
																	}}
																/>
															</div>
														)}
													</div>
												)}
											</div>
											{isInvalid && <FieldError errors={field.state.meta.errors} />}
										</Field>
									);
								}}
							</form.Field>
							<form.Field name="additionalFilePaths">
								{(field) => (
									<AdditionalFilesField
										composePath={composePath}
										entries={fileTreeEntries ?? []}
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
												{application?.composeSettingsDisabledByHub && (
													<FieldDescription>{m.composeSettingsDisabledByHub()}</FieldDescription>
												)}
											</FieldContent>
											<Switch
												id={field.name}
												checked={field.state.value && !application?.composeSettingsDisabledByHub}
												onCheckedChange={(checked) => field.handleChange(checked)}
												disabled={!canUpdate || !!application?.composeSettingsDisabledByHub}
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
								onConfirm={async () => await deleteApp()}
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

function TreePlaceholder({ children }: { children: React.ReactNode }) {
	return <div className="p-2 text-sm text-muted-foreground">{children}</div>;
}

function optionsWithCurrent(
	items: { id: string; name: string }[] | undefined,
	currentId: string | undefined,
	currentName: string | undefined,
) {
	const options = items?.map((item) => ({ label: item.name, value: item.id })) ?? [];
	if (currentId && currentName && !options.some((option) => option.value === currentId)) {
		options.push({ label: currentName, value: currentId });
	}
	return options;
}

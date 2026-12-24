import type z from "zod";
import { createApplication } from "@/lib/applications";
import type { SharedDialogProps } from "@/hooks/use-shared-dialog";
import { toast } from "@/components/ui/toast";
import { useForm, useStore } from "@tanstack/react-form";
import { defineStepper } from "@stepperize/react";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { useAgents } from "@/lib/agents";
import { useRepositories } from "@/lib/repositories";
import { m } from "@/lib/paraglide/messages";
import { Separator } from "@/components/ui/separator";
import { AdditionalFilesField } from "@/components/applications/additional-files-field";
import {
	applicationSchema,
	defaultImagePollIntervalSeconds,
	imagePollingSchema,
	minImagePollIntervalSeconds,
	sourceListeners,
	useRepositorySource,
} from "@/components/applications/application-form";
import { ComposeFileField } from "@/components/applications/compose-file-field";
import { WizardNavigation, WizardSteps } from "@/components/dialogs/wizard";
import LucideIconPicker, { type LucideIconName } from "@/components/lucide-icon-picker";
import { toastError } from "@/components/toast-error";
import {
	CheckboxField,
	isFieldInvalid,
	NumberField,
	SelectField,
	SwitchField,
	TextField,
	toOptions,
} from "@/components/form-fields";
import { validateFields } from "@/lib/validate-fields";

const defaultApplicationIcon: LucideIconName = "box";

const { Stepper } = defineStepper([{ id: "details" }, { id: "source" }, { id: "imagePolling" }]);

// Checked before the wizard moves on, the last step is checked with the whole form when it is submitted.
const stepFields = {
	details: ["name", "icon", "agentId", "deleteOldImages"],
	source: ["repositoryId", "branch", "path", "additionalFilePaths", "composeSettingsEnabled"],
	imagePolling: [],
} as const;

// Not extended from the application schema, as only the interval depends on another field.
const createSchema = applicationSchema.and(imagePollingSchema);

export default function CreateApplicationDialog({
	open,
	onOpenChange: setOpen,
	finalFocus,
}: SharedDialogProps) {
	// Only loaded while open, the closed dialog sits on several pages.
	const { data: agents, isLoading: isAgentsLoading } = useAgents({ enabled: open });
	const { data: repos, isLoading: isReposLoading } = useRepositories({ enabled: open });

	const form = useForm({
		defaultValues: {
			name: "",
			icon: defaultApplicationIcon,
			repositoryId: "",
			agentId: "",
			branch: "",
			path: "",
			additionalFilePaths: [],
			imagePollEnabled: false,
			imagePollIntervalSeconds: defaultImagePollIntervalSeconds,
			deleteOldImages: false,
			composeSettingsEnabled: true,
		} as z.infer<typeof createSchema>,
		validators: {
			onSubmit: createSchema,
		},
		onSubmit: async ({ value }) => {
			try {
				await createApplication({
					...value,
					imagePollIntervalSeconds: value.imagePollEnabled
						? value.imagePollIntervalSeconds
						: defaultImagePollIntervalSeconds,
				});
				toast.add({ type: "success", title: m.applicationCreated() });
				setOpen(false);
				form.reset();
			} catch (err) {
				toastError(err, m.failedSaveApplication());
			}
		},
	});

	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);
	const repositoryId = useStore(form.store, (state) => state.values.repositoryId);
	const branch = useStore(form.store, (state) => state.values.branch);
	const composePath = useStore(form.store, (state) => state.values.path);
	const imagePollEnabled = useStore(form.store, (state) => state.values.imagePollEnabled);

	const { branches, isBranchesLoading, fileSource } = useRepositorySource({
		repositoryId,
		branch,
	});

	const handleClose = () => {
		setOpen(false);
		form.reset();
	};

	async function handleNext(step: keyof typeof stepFields, advance: () => void) {
		if (await validateFields(form, stepFields[step])) {
			advance();
		}
	}

	return (
		<ResponsiveDialog open={open} onOpenChange={(next) => (next ? setOpen(true) : handleClose())}>
			<ResponsiveDialogContent
				className="flex max-h-[90dvh] flex-col sm:max-w-106.25"
				finalFocus={finalFocus}
			>
				<ResponsiveDialogHeader>
					<ResponsiveDialogTitle className="flex items-center gap-2">
						{m.addApplication()}
					</ResponsiveDialogTitle>
					<ResponsiveDialogDescription className="py-2">
						{m.addApplicationDescription()}
					</ResponsiveDialogDescription>
				</ResponsiveDialogHeader>

				<form
					className="-m-1 min-h-0 min-w-0 flex-1 overflow-x-hidden overflow-y-auto p-1"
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
										m.details(),
										m.applicationSettingsSource(),
										m.imageUpdatesSectionTitle(),
									]}
								/>

								{stepper.match({
									details: () => (
										<Stepper.Content
											step="details"
											render={(props) => (
												<FieldGroup {...props}>
													<form.Field name="name">
														{(field) => (
															<TextField
																field={field}
																label={m.name()}
																placeholder={m.applicationNamePlaceholder()}
																autoFocus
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
																/>
															</Field>
														)}
													</form.Field>

													<form.Field name="agentId">
														{(field) => (
															<SelectField
																field={field}
																id="agent-select"
																label={m.columnAgent()}
																placeholder={m.selectAgent()}
																options={toOptions(agents)}
																isLoading={isAgentsLoading}
																inline
															/>
														)}
													</form.Field>

													<form.Field name="deleteOldImages">
														{(field) => (
															<CheckboxField
																field={field}
																label={m.deleteOldImages()}
																hint={m.deleteOldImagesDescription()}
															/>
														)}
													</form.Field>
												</FieldGroup>
											)}
										/>
									),
									source: () => (
										<Stepper.Content
											step="source"
											render={(props) => (
												<FieldGroup {...props}>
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
																options={toOptions(repos)}
																isLoading={isReposLoading}
																inline
															/>
														)}
													</form.Field>

													<form.Field
														name="branch"
														listeners={{ onChange: sourceListeners.branch }}
													>
														{(field) => (
															<SelectField
																field={field}
																id="branch-select"
																label={m.branch()}
																placeholder={
																	repositoryId ? m.selectBranch() : m.selectRepositoryFirst()
																}
																options={(branches ?? []).map((name) => ({
																	label: name,
																	value: name,
																}))}
																isLoading={isBranchesLoading}
																loadingText={m.loadingBranchesDots()}
																disabled={!repositoryId || isBranchesLoading}
																inline
															/>
														)}
													</form.Field>

													<form.Field name="path" listeners={{ onChange: sourceListeners.path }}>
														{(field) => (
															<ComposeFileField
																source={fileSource}
																value={field.state.value}
																invalid={isFieldInvalid(field)}
																errors={field.state.meta.errors}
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
															/>
														)}
													</form.Field>
													<form.Field name="composeSettingsEnabled">
														{(field) => (
															<SwitchField
																field={field}
																label={m.composeSettings()}
																hint={m.composeSettingsDescription()}
															/>
														)}
													</form.Field>
												</FieldGroup>
											)}
										/>
									),
									imagePolling: () => (
										<Stepper.Content
											step="imagePolling"
											render={(props) => (
												<FieldGroup {...props}>
													<p className="text-sm font-medium">{m.imagePollSectionTitle()}</p>

													<form.Field name="imagePollEnabled">
														{(field) => (
															<SwitchField
																field={field}
																label={m.imagePollEnabled()}
																hint={m.imagePollEnabledDescription()}
															/>
														)}
													</form.Field>

													{imagePollEnabled && (
														<form.Field name="imagePollIntervalSeconds">
															{(field) => (
																<NumberField
																	field={field}
																	label={m.imagePollIntervalSeconds()}
																	hint={m.imagePollIntervalHint({
																		min: minImagePollIntervalSeconds,
																	})}
																	min={minImagePollIntervalSeconds}
																/>
															)}
														</form.Field>
													)}
												</FieldGroup>
											)}
										/>
									),
								})}

								<Separator />

								<WizardNavigation
									Stepper={Stepper}
									action={stepper.isLast ? "submit" : "next"}
									isFirst={stepper.isFirst}
									onNext={(advance) => void handleNext(stepper.current.id, advance)}
									onClose={handleClose}
									isSubmitting={isSubmitting}
									submitLabel={m.addApplication()}
								/>
							</>
						)}
					</Stepper.Root>
				</form>
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

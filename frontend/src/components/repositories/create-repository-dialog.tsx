import { TextField } from "@/components/form-fields";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import {
	createRepository,
	testRepositoryConnection,
	repositoryProviders,
	repositorySyncTypes,
	tokenAuth,
	type Repository,
	type RepositoryProvider,
} from "@/lib/repositories";
import { useRef, useState } from "react";
import { Loader2Icon } from "lucide-react";
import type { SharedDialogProps } from "@/hooks/use-shared-dialog";
import { useForm } from "@tanstack/react-form";
import { z } from "zod";
import { Field, FieldGroup, FieldContent, FieldLabel, FieldTitle } from "@/components/ui/field";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { defineStepper } from "@stepperize/react";
import { cn, errorMessage } from "@/lib/utils";
import ErrorAlert from "@/components/alerts/error-alert";
import { StatusAlert } from "@/components/alerts/status-alert";
import { m } from "@/lib/paraglide/messages";
import { WizardNavigation, WizardSteps } from "@/components/dialogs/wizard";
import { toastError } from "@/components/toast-error";
import { GitProviderIcon } from "./git-provider-icon";
import { authTokenSchema } from "./repository-form";
import { RepositorySyncNextSteps, SyncTypeRadioGroup } from "./repository-sync-settings";
import { validateFields } from "@/lib/validate-fields";

const providers: Record<
	RepositoryProvider,
	{ label: string; placeholderUrl: string; disabled?: boolean }
> = {
	github: { label: "GitHub", placeholderUrl: "https://github.com/org/repo" },
	gitlab: { label: "GitLab", placeholderUrl: "https://gitlab.com/group/project" },
	gitea: { label: "Gitea", placeholderUrl: "https://gitea.example.com/org/repo" },
	azure_devops: {
		label: "Azure DevOps",
		placeholderUrl: "https://dev.azure.com/org/project/_git/repository",
	},
	bitbucket: {
		label: "Bitbucket",
		placeholderUrl: "https://bitbucket.org/workspace/repository",
		disabled: true,
	},
	generic: {
		label: "Generic",
		placeholderUrl: "https://git.example.com/org/repo",
		disabled: true,
	},
};

const { Stepper } = defineStepper([
	{ id: "provider" },
	{ id: "repository" },
	{ id: "syncType" },
	{ id: "summary" },
]);

const repositorySchema = z.object({
	url: z.url({ error: m.validationRepositoryUrlInvalid(), protocol: /^https?$/ }).trim(),
	provider: z.enum(repositoryProviders),
	authToken: authTokenSchema,
	syncType: z.enum(repositorySyncTypes),
});

type RepoFormValues = z.infer<typeof repositorySchema>;

function useRepoForm(onSubmit: (args: { value: RepoFormValues }) => Promise<void>) {
	const defaultValues: RepoFormValues = {
		url: "",
		provider: "github",
		authToken: "",
		syncType: "webhook",
	};

	return useForm({
		defaultValues,
		validators: { onSubmit: repositorySchema },
		onSubmit,
	});
}
type RepoFormApi = ReturnType<typeof useRepoForm>;

function ProviderStepContent({ form }: { form: RepoFormApi }) {
	return (
		<form.Field name="provider">
			{(field) => (
				<>
					<p className="text-muted-foreground text-sm mb-4">{m.selectProviderDescription()}</p>
					<RadioGroup
						value={field.state.value}
						onValueChange={(provider: RepositoryProvider) => field.handleChange(provider)}
						className="grid grid-cols-3 gap-3"
					>
						{repositoryProviders.map((provider) => {
							const { label, disabled } = providers[provider];
							const inputId = `provider-${provider}`;
							return (
								<FieldLabel
									key={provider}
									htmlFor={inputId}
									className={cn(
										"transition-colors",
										disabled ? "cursor-not-allowed opacity-60" : "cursor-pointer",
									)}
								>
									<Field
										className="relative aspect-square items-center justify-center p-4 text-center"
										data-disabled={disabled ? "true" : undefined}
									>
										<RadioGroupItem
											value={provider}
											id={inputId}
											disabled={disabled}
											className="hidden"
										/>
										<FieldContent className="items-center justify-center gap-2">
											<GitProviderIcon provider={provider} alt={label} className="h-10 w-10" />
											<FieldTitle className="justify-center text-base">{label}</FieldTitle>
											{disabled ? (
												<span className="text-xs text-muted-foreground">
													{m.repositoryProviderUnavailable()}
												</span>
											) : null}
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

function RepositoryStepContent({ form, error }: { form: RepoFormApi; error: string | undefined }) {
	return (
		<form.Subscribe selector={(state) => state.values.provider}>
			{(provider) => (
				<>
					<p className="text-muted-foreground text-sm mb-4">
						{m.repositoryConnectionDescription()}
					</p>
					<FieldGroup>
						<form.Field name="url">
							{(field) => (
								<TextField
									field={field}
									label={m.repository()}
									placeholder={providers[provider].placeholderUrl}
									autoFocus
								/>
							)}
						</form.Field>
						<form.Field name="authToken">
							{(field) => (
								<TextField
									field={field}
									label={m.authToken()}
									hint={m.authTokenRecommendedHint()}
									type="password"
									placeholder={m.authTokenPlaceholder()}
								/>
							)}
						</form.Field>
						{error && <ErrorAlert title={m.cantConnectToRepository()} error={error} />}
					</FieldGroup>
				</>
			)}
		</form.Subscribe>
	);
}

function SyncTypeStepContent({ form }: { form: RepoFormApi }) {
	return (
		<>
			<p className="text-muted-foreground text-sm mb-4">{m.syncTypeDescription()}</p>
			<FieldGroup>
				<form.Field name="syncType">
					{(field) => (
						<SyncTypeRadioGroup
							value={field.state.value}
							onChange={field.handleChange}
							onBlur={field.handleBlur}
						/>
					)}
				</form.Field>
			</FieldGroup>
		</>
	);
}

export default function CreateRepositoryDialog({
	open,
	onOpenChange: setOpen,
	finalFocus,
}: SharedDialogProps) {
	const [isLoading, setIsLoading] = useState(false);
	const [error, setError] = useState<string | undefined>();
	const stepperRef = useRef<{ next: () => Promise<unknown> } | null>(null);
	const [created, setCreated] = useState<Repository>();

	const form = useRepoForm(async ({ value }) => {
		setIsLoading(true);
		try {
			setCreated(
				await createRepository({
					url: value.url,
					provider: value.provider,
					syncType: value.syncType,
					...tokenAuth(value.authToken),
				}),
			);
			void stepperRef.current?.next();
		} catch (err) {
			toastError(err, m.unexpectedError());
		} finally {
			setIsLoading(false);
		}
	});

	const handleClose = () => {
		setOpen(false);
		form.reset();
	};

	async function handleNext(stepId: string, advance: () => void) {
		if (stepId === "repository") {
			if (!(await validateFields(form, ["url", "authToken"]))) {
				return;
			}

			setIsLoading(true);
			try {
				await testRepositoryConnection({
					provider: form.getFieldValue("provider"),
					url: form.getFieldValue("url"),
					...tokenAuth(form.getFieldValue("authToken")),
				});
			} catch (err) {
				setError(errorMessage(err, m.failedConnectRepository()));
				return;
			} finally {
				setIsLoading(false);
			}
		}

		setError(undefined);
		advance();
	}

	return (
		<ResponsiveDialog
			open={open}
			onOpenChange={(next) => (next ? setOpen(true) : handleClose())}
			disablePointerDismissal={true}
		>
			<ResponsiveDialogContent className="sm:max-w-md overflow-hidden" finalFocus={finalFocus}>
				{isLoading && (
					<div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-3 bg-background/80 backdrop-blur-sm">
						<Loader2Icon className="h-8 w-8 animate-spin text-primary" />
						<p className="text-sm text-muted-foreground">{m.loadingDots()}</p>
					</div>
				)}
				<ResponsiveDialogHeader>
					<ResponsiveDialogTitle>{m.addRepository()}</ResponsiveDialogTitle>
				</ResponsiveDialogHeader>
				<form
					className="max-w-[calc(var(--container-md)-2rem)]"
					onSubmit={async (e) => {
						e.preventDefault();
						await form.handleSubmit();
					}}
				>
					<Stepper.Root key={String(open)} className="w-full space-y-6" orientation="horizontal">
						{(stepper) => {
							stepperRef.current = stepper;

							return (
								<>
									<WizardSteps
										Stepper={Stepper}
										currentIndex={stepper.index}
										labels={[
											m.repositoryStepProvider(),
											m.repositoryStepSource(),
											m.repositoryStepSync(),
											m.repositoryStepReview(),
										]}
									/>

									{stepper.match({
										provider: () => (
											<Stepper.Content
												step="provider"
												render={(props) => (
													<div {...props}>
														<ProviderStepContent form={form} />
													</div>
												)}
											/>
										),
										repository: () => (
											<Stepper.Content
												step="repository"
												render={(props) => (
													<div {...props}>
														<RepositoryStepContent form={form} error={error} />
													</div>
												)}
											/>
										),
										syncType: () => (
											<Stepper.Content
												step="syncType"
												render={(props) => (
													<div {...props}>
														<SyncTypeStepContent form={form} />
													</div>
												)}
											/>
										),
										summary: () => (
											<Stepper.Content
												step="summary"
												render={(props) => (
													<div {...props}>
														<StatusAlert
															tone="success"
															title={m.repositoryConnectedTitle()}
															className="mt-2"
														>
															{m.repositoryConnectedDescription()}
														</StatusAlert>
														<RepositorySyncNextSteps
															webhookUrl={created?.webhookUrl}
															webhookSecret={created?.webhookSecret}
														/>
													</div>
												)}
											/>
										),
									})}

									<WizardNavigation
										Stepper={Stepper}
										action={
											stepper.current.id === "syncType"
												? "submit"
												: stepper.isLast
													? "done"
													: "next"
										}
										isFirst={stepper.isFirst}
										onNext={(advance) => void handleNext(stepper.current.id, advance)}
										onClose={handleClose}
										isSubmitting={isLoading}
										submitLabel={m.connectRepository()}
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

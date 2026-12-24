import { createFileRoute } from "@tanstack/react-router";
import { Button } from "@/components/ui/button";
import { Separator } from "@/components/ui/separator";
import { useState } from "react";
import { useForm, useStore } from "@tanstack/react-form";
import { Field, FieldGroup } from "@/components/ui/field";
import {
	updateRepository,
	type Repository,
	type RepositorySyncType,
	useRepository,
	useRepositoryBranches,
} from "@/lib/repositories";
import {
	RepositorySyncNextSteps,
	SyncTypeRadioGroup,
} from "@/components/repositories/repository-sync-settings";
import {
	defaultPollingIntervalSeconds,
	pollingIntervalLimits,
	pollingIntervalSchema,
} from "@/components/repositories/repository-form";
import { StatusAlert } from "@/components/alerts/status-alert";
import ErrorAlert from "@/components/alerts/error-alert";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { LabelWithInfo } from "@/components/info-tooltip";
import { useFetch } from "@/lib/api";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { errorMessage } from "@/lib/utils";
import { NumberField } from "@/components/form-fields";
import { MultiCombobox } from "@/components/multi-combobox";
import { SwitchFieldRow } from "@/components/switch-row";

const oidcActions = {
	both: {
		label: () => m.githubActionsOIDCActionsBoth(),
		allows: { githubActionsOIDCAllowRepoSync: true, githubActionsOIDCAllowImageSync: true },
	},
	repoSyncOnly: {
		label: () => m.githubActionsOIDCActionsRepoSyncOnly(),
		allows: { githubActionsOIDCAllowRepoSync: true, githubActionsOIDCAllowImageSync: false },
	},
	imageSyncOnly: {
		label: () => m.githubActionsOIDCActionsImageSyncOnly(),
		allows: { githubActionsOIDCAllowRepoSync: false, githubActionsOIDCAllowImageSync: true },
	},
};
type OIDCActions = keyof typeof oidcActions;
const oidcActionOptions = Object.entries(oidcActions).map(([value, { label }]) => ({
	value: value as OIDCActions,
	label: label(),
}));

function WorkflowsComboboxField({
	repositoryId,
	id,
	value,
	onChange,
	onBlur,
	disabled,
}: {
	repositoryId: string;
	id: string;
	value: string[];
	onChange: (value: string[]) => void;
	onBlur: () => void;
	disabled: boolean;
}) {
	const [query, setQuery] = useState("");
	// Spare the rate limit of the Git provider
	const { data: workflows = [] } = useFetch<string[]>(`/repositories/${repositoryId}/workflows`, {
		revalidateOnFocus: false,
		shouldRetryOnError: false,
	});

	const trimmed = query.trim();
	const matches = workflows.filter((name) => name.toLowerCase().includes(trimmed.toLowerCase()));
	const canAdd =
		/\.ya?ml$/i.test(trimmed) && !value.includes(trimmed) && !matches.includes(trimmed);
	const items = canAdd ? [trimmed, ...matches] : matches;

	return (
		<MultiCombobox
			id={id}
			items={items}
			renderItem={(item) =>
				canAdd && item === trimmed ? m.githubActionsOIDCAddWorkflow({ value: item }) : item
			}
			value={value}
			onChange={(next) => {
				onChange(next);
				setQuery("");
			}}
			onBlur={onBlur}
			search={{ query, onQueryChange: setQuery }}
			placeholder={m.githubActionsOIDCAllowedWorkflowsPlaceholder()}
			empty={m.githubActionsOIDCAllowedWorkflowsEmpty()}
			disabled={disabled}
		/>
	);
}

export const Route = createFileRoute("/_authenticated/repositories/$id/settings/sync")({
	component: RepositorySyncPage,
	head: () => ({
		meta: [{ title: `${m.pageRepositories()} - ${m.editRepositorySyncShort()}` }],
	}),
});

const { min, max } = pollingIntervalLimits;

interface SyncFormValues {
	syncType: RepositorySyncType;
	pollingIntervalSeconds: number;
	oidcEnabled: boolean;
	oidcActions: OIDCActions;
	oidcBranches: string[];
	oidcWorkflows: string[];
}

function toFormValues(repository: Repository | undefined): SyncFormValues {
	return {
		syncType: repository?.syncType ?? "webhook",
		pollingIntervalSeconds: repository?.pollingIntervalSeconds ?? defaultPollingIntervalSeconds,
		oidcEnabled: repository?.githubActionsOIDCEnabled ?? false,
		oidcActions:
			repository?.githubActionsOIDCAllowRepoSync === false
				? "imageSyncOnly"
				: repository?.githubActionsOIDCAllowImageSync === false
					? "repoSyncOnly"
					: "both",
		oidcBranches: repository?.githubActionsOIDCAllowedBranches ?? [],
		oidcWorkflows: repository?.githubActionsOIDCAllowedWorkflows ?? [],
	};
}

function toRequest(values: SyncFormValues) {
	return {
		syncType: values.syncType,
		pollingIntervalSeconds:
			values.syncType === "polling" ? values.pollingIntervalSeconds : undefined,
		githubActionsOIDCEnabled: values.oidcEnabled,
		...oidcActions[values.oidcActions].allows,
		githubActionsOIDCAllowedBranches: values.oidcBranches,
		githubActionsOIDCAllowedWorkflows: values.oidcWorkflows,
	};
}

function RepositorySyncPage() {
	const { id } = Route.useParams();
	const { data: repository } = useRepository(id);
	const { data: branches } = useRepositoryBranches(repository?.provider === "github" ? id : "");
	const { can } = usePermissions();
	const canUpdate = can("repository", "update", id);

	const [error, setError] = useState<string | undefined>();
	const [saved, setSaved] = useState<Repository>();

	const form = useForm({
		defaultValues: toFormValues(repository),
		onSubmit: async ({ value }) => {
			setError(undefined);
			try {
				setSaved(await updateRepository(id, toRequest(value)));
			} catch (err) {
				setError(errorMessage(err, m.failedUpdateRepository()));
			}
		},
	});
	const isLoading = useStore(form.store, (state) => state.isSubmitting);

	return (
		<div className="space-y-6">
			<Card>
				<CardHeader>
					<CardTitle>{m.editRepositorySync()}</CardTitle>
					<CardDescription>{m.editRepositorySyncDescription()}</CardDescription>
				</CardHeader>
				<Separator />
				<CardContent>
					{saved ? (
						<div className="space-y-2 max-w-xl">
							<StatusAlert tone="success" title={m.repositorySyncUpdatedTitle()} className="mt-2">
								{m.repositorySyncUpdatedDescription()}
							</StatusAlert>
							<RepositorySyncNextSteps
								webhookUrl={saved.webhookUrl}
								webhookSecret={saved.webhookSecret}
							/>
							<div className="pt-2">
								<Button type="button" variant="outline" onClick={() => setSaved(undefined)}>
									{m.close()}
								</Button>
							</div>
						</div>
					) : (
						<form
							onSubmit={async (e) => {
								e.preventDefault();
								await form.handleSubmit();
							}}
						>
							<FieldGroup className="max-w-xl">
								<form.Field name="syncType">
									{(field) => (
										<SyncTypeRadioGroup
											value={field.state.value}
											onChange={field.handleChange}
											onBlur={field.handleBlur}
											disabled={!canUpdate}
										/>
									)}
								</form.Field>

								<form.Subscribe selector={(state) => state.values.syncType}>
									{(syncType) =>
										syncType === "polling" ? (
											<form.Field
												name="pollingIntervalSeconds"
												validators={{ onSubmit: pollingIntervalSchema }}
											>
												{(field) => (
													<NumberField
														field={field}
														label={m.pollingIntervalSeconds()}
														hint={m.pollingIntervalHint({ min, max, hours: max / 3600 })}
														min={min}
														max={max}
														disabled={!canUpdate}
													/>
												)}
											</form.Field>
										) : null
									}
								</form.Subscribe>

								{repository?.provider === "github" && (
									<>
										<Separator />
										<form.Field name="oidcEnabled">
											{(field) => (
												<SwitchFieldRow
													field={field}
													label={m.githubActionsOIDCEnabled()}
													info={m.githubActionsOIDCEnabledTooltip()}
													disabled={!canUpdate}
												/>
											)}
										</form.Field>

										<form.Subscribe selector={(state) => state.values.oidcEnabled}>
											{(oidcEnabled) =>
												oidcEnabled ? (
													<>
														<form.Field name="oidcActions">
															{(field) => (
																<Field>
																	<LabelWithInfo
																		htmlFor={field.name}
																		info={m.githubActionsOIDCAllowedActionsTooltip()}
																	>
																		{m.githubActionsOIDCAllowedActions()}
																	</LabelWithInfo>
																	<Select
																		items={oidcActionOptions}
																		value={field.state.value}
																		disabled={!canUpdate}
																		onValueChange={(value: OIDCActions | null) => {
																			if (value) {
																				field.handleChange(value);
																			}
																		}}
																	>
																		<SelectTrigger id={field.name} className="w-full">
																			<SelectValue />
																		</SelectTrigger>
																		<SelectContent>
																			{oidcActionOptions.map(({ value, label }) => (
																				<SelectItem key={value} value={value}>
																					{label}
																				</SelectItem>
																			))}
																		</SelectContent>
																	</Select>
																</Field>
															)}
														</form.Field>

														<form.Field name="oidcBranches">
															{(field) => (
																<Field>
																	<LabelWithInfo
																		htmlFor={field.name}
																		info={m.githubActionsOIDCAllowedBranchesTooltip()}
																	>
																		{m.githubActionsOIDCAllowedBranches()}
																	</LabelWithInfo>
																	<MultiCombobox
																		id={field.name}
																		items={branches ?? []}
																		value={field.state.value}
																		onChange={field.handleChange}
																		placeholder={m.githubActionsOIDCAllowedBranchesPlaceholder()}
																		empty={m.noBranchesAvailable()}
																		disabled={!canUpdate}
																	/>
																</Field>
															)}
														</form.Field>

														<form.Field name="oidcWorkflows">
															{(field) => (
																<Field>
																	<LabelWithInfo
																		htmlFor={field.name}
																		info={m.githubActionsOIDCAllowedWorkflowsTooltip()}
																	>
																		{m.githubActionsOIDCAllowedWorkflows()}
																	</LabelWithInfo>
																	<WorkflowsComboboxField
																		repositoryId={id}
																		id={field.name}
																		value={field.state.value}
																		onChange={field.handleChange}
																		onBlur={field.handleBlur}
																		disabled={!canUpdate}
																	/>
																</Field>
															)}
														</form.Field>
													</>
												) : null
											}
										</form.Subscribe>
									</>
								)}

								<form.Subscribe selector={(state) => state.values}>
									{(values) => {
										const unchanged =
											JSON.stringify(toRequest(values)) ===
											JSON.stringify(toRequest(toFormValues(repository)));
										return (
											<>
												{error && <ErrorAlert error={error} />}
												{canUpdate && (
													<div className="flex flex-wrap gap-2 pt-2">
														<Button type="submit" disabled={isLoading || unchanged || !repository}>
															{m.updateRepository()}
														</Button>
														<Button
															type="button"
															variant="outline"
															onClick={() => {
																setError(undefined);
																form.reset();
															}}
															disabled={isLoading}
														>
															{m.cancel()}
														</Button>
													</div>
												)}
											</>
										);
									}}
								</form.Subscribe>
							</FieldGroup>
						</form>
					)}
				</CardContent>
			</Card>
		</div>
	);
}

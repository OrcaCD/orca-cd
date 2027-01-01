import { useForm, useStore } from "@tanstack/react-form";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { agentSchema } from "@/components/agents/create-agent-dialog";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import LucideIconPicker, { type LucideIconName } from "@/components/lucide-icon-picker";
import { Button } from "@/components/ui/button";
import {
	Card,
	CardAction,
	CardContent,
	CardDescription,
	CardFooter,
	CardHeader,
	CardTitle,
} from "@/components/ui/card";
import { Field, FieldDescription, FieldError, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { Textarea } from "@/components/ui/textarea";
import { toast } from "@/components/ui/toast";
import { deleteAgent, updateAgent, type Agent } from "@/lib/agents";
import { useFetch } from "@/lib/api";
import { parseIpList } from "@/lib/ip";
import { m } from "@/lib/paraglide/messages";
import { useCanOnApplicationsOf, usePermissions } from "@/lib/permissions";

export const Route = createFileRoute("/_authenticated/agents/$id/settings/general")({
	component: AgentGeneralSettingsPage,
	head: () => ({
		meta: [{ title: `${m.pageAgents()} - ${m.general()}` }],
	}),
});

function toFormValues(agent: Agent) {
	return {
		name: agent.name,
		icon: agent.icon,
		allowedIps: (agent.allowedIps ?? []).join("\n"),
	};
}

function AgentGeneralSettingsPage() {
	const { id } = Route.useParams();
	const { data: agent, mutate: mutateAgent } = useFetch<Agent>(`/agents/${id}`);
	const navigate = useNavigate();
	const { can } = usePermissions();
	const canOnApplicationsOf = useCanOnApplicationsOf("agentId");
	const canUpdate = can("agent", "update", id);
	// Its applications are deleted with it
	const canDelete =
		can("agent", "delete", id) && canOnApplicationsOf(id, "delete", agent?.appsCount);

	async function handleDelete() {
		try {
			await deleteAgent(id);
			toast.add({ type: "success", title: m.agentDeleted({ name: agent?.name || id }) });
			await navigate({ to: "/agents" });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedDeleteAgent(),
			});
		}
	}

	if (!agent) {
		return <Skeleton className="h-96 w-full" />;
	}

	return (
		<div className="flex flex-col gap-6">
			<AgentGeneralForm
				agent={agent}
				canUpdate={canUpdate}
				onSaved={(updated) => mutateAgent(updated, { revalidate: false })}
			/>

			{canDelete && (
				<Card className="ring-destructive/30">
					<CardHeader>
						<CardTitle className="text-destructive">{m.dangerZone()}</CardTitle>
						<CardDescription>{m.deleteAgentHint()}</CardDescription>
						<CardAction className="self-center">
							<ConfirmationDialog
								onConfirm={handleDelete}
								triggerProps={{ variant: "destructive" }}
								triggerText={
									<>
										<Trash2 />
										{m.delete()}
									</>
								}
								title={m.deleteAgentCardTitle()}
								description={m.deleteAgentCardDescription({ name: agent.name })}
							/>
						</CardAction>
					</CardHeader>
				</Card>
			)}
		</div>
	);
}

// Mounted only once the agent is loaded, so the form starts with its values
function AgentGeneralForm({
	agent,
	canUpdate,
	onSaved,
}: {
	agent: Agent;
	canUpdate: boolean;
	onSaved: (agent: Agent) => Promise<unknown>;
}) {
	const id = agent.id;
	const [isSubmitting, setIsSubmitting] = useState(false);

	const form = useForm({
		defaultValues: toFormValues(agent),
		validators: { onSubmit: agentSchema },
		onSubmit: async ({ value }) => {
			setIsSubmitting(true);
			try {
				const updated = await updateAgent(id, {
					name: value.name,
					icon: value.icon,
					allowedIps: parseIpList(value.allowedIps),
				});
				// Update the cache first, otherwise the form falls back to the stale defaults after the reset
				await onSaved(updated);
				form.reset(toFormValues(updated));
				toast.add({ type: "success", title: m.agentUpdated() });
			} catch (err) {
				toast.add({
					type: "error",
					title: err instanceof Error ? err.message : m.failedSaveAgent(),
				});
			} finally {
				setIsSubmitting(false);
			}
		},
	});
	const isPristine = useStore(form.store, (state) => state.isDefaultValue);
	const lastIp = agent.lastIp;

	return (
		<Card>
			<CardHeader>
				<CardTitle>{m.general()}</CardTitle>
				<CardDescription>{m.agentGeneralDescription()}</CardDescription>
			</CardHeader>
			<Separator />
			<form
				onSubmit={async (e) => {
					e.preventDefault();
					await form.handleSubmit();
				}}
			>
				<CardContent>
					<FieldGroup className="max-w-2xl">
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
												placeholder={m.agentNamePlaceholder()}
												aria-invalid={isInvalid}
												disabled={!canUpdate}
											/>
											{isInvalid && <FieldError errors={field.state.meta.errors} />}
										</Field>
									);
								}}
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
											disabled={!canUpdate}
										/>
									</Field>
								)}
							</form.Field>
						</div>

						<form.Field name="allowedIps">
							{(field) => {
								const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;
								return (
									<Field data-invalid={isInvalid}>
										<FieldLabel htmlFor={field.name}>
											{m.agentAllowedIps()} {m.optional()}
										</FieldLabel>
										<Textarea
											id={field.name}
											value={field.state.value}
											onBlur={field.handleBlur}
											onChange={(e) => field.handleChange(e.target.value)}
											placeholder={m.agentAllowedIpsPlaceholder()}
											className="min-h-24 font-mono text-sm"
											aria-invalid={isInvalid}
											disabled={!canUpdate}
										/>
										<FieldDescription>{m.agentAllowedIpsTooltip()}</FieldDescription>
										{canUpdate && (
											<div>
												<Button
													type="button"
													variant="outline"
													size="sm"
													disabled={!lastIp || parseIpList(field.state.value).includes(lastIp)}
													onClick={() => {
														if (!lastIp) {
															return;
														}
														const current = field.state.value.trimEnd();
														field.handleChange(current ? `${current}\n${lastIp}` : lastIp);
													}}
												>
													<Plus />
													{m.agentAllowedIpsAddLast()}
													{lastIp && <span className="font-mono">({lastIp})</span>}
												</Button>
											</div>
										)}
										{isInvalid && <FieldError errors={field.state.meta.errors} />}
									</Field>
								);
							}}
						</form.Field>
					</FieldGroup>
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
	);
}

import { TextField } from "@/components/form-fields";
import { useForm, useStore } from "@tanstack/react-form";
import { createFileRoute, useNavigate } from "@tanstack/react-router";
import { Plus, Trash2 } from "lucide-react";
import { agentSchema } from "@/components/agents/agent-schema";
import { useAgentDelete } from "@/components/agents/use-agent-delete";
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
import { Field, FieldGroup, FieldLabel } from "@/components/ui/field";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import { toast } from "@/components/ui/toast";
import { updateAgent, type Agent, useAgent } from "@/lib/agents";
import { parseIpList } from "@/lib/ip";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { toastError } from "@/components/toast-error";
import { AllowedIpsField } from "@/components/agents/allowed-ips-field";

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
	const { data: agent, mutate: mutateAgent } = useAgent(id);
	const navigate = useNavigate();
	const { can } = usePermissions();
	const { canDelete, remove } = useAgentDelete(agent);
	const canUpdate = can("agent", "update", id);

	async function handleDelete() {
		if (await remove()) {
			await navigate({ to: "/agents" });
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

	const form = useForm({
		defaultValues: toFormValues(agent),
		validators: { onSubmit: agentSchema },
		onSubmit: async ({ value }) => {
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
				toastError(err, m.failedSaveAgent());
			}
		},
	});
	const isSubmitting = useStore(form.store, (state) => state.isSubmitting);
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
								{(field) => (
									<TextField
										field={field}
										label={m.name()}
										placeholder={m.agentNamePlaceholder()}
										disabled={!canUpdate}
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
											disabled={!canUpdate}
										/>
									</Field>
								)}
							</form.Field>
						</div>

						<form.Field name="allowedIps">
							{(field) => (
								<AllowedIpsField field={field} disabled={!canUpdate}>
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
								</AllowedIpsField>
							)}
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

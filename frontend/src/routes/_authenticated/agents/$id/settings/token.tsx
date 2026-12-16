import { createFileRoute } from "@tanstack/react-router";
import { KeyRound, ShieldAlert } from "lucide-react";
import { useState } from "react";
import SuccessAlert from "@/components/alerts/success-alert";
import CopyButton from "@/components/copy-btn";
import ConfirmationDialog from "@/components/dialogs/confirm-dialog";
import { Button } from "@/components/ui/button";
import {
	Card,
	CardAction,
	CardContent,
	CardDescription,
	CardHeader,
	CardTitle,
} from "@/components/ui/card";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { toast } from "@/components/ui/toast";
import { rotateAgentToken, type Agent } from "@/lib/agents";
import { useFetch } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";

export const Route = createFileRoute("/_authenticated/agents/$id/settings/token")({
	component: AgentTokenPage,
	head: () => ({
		meta: [{ title: `${m.pageAgents()} - ${m.authToken()}` }],
	}),
});

function AgentTokenPage() {
	const { id } = Route.useParams();
	const { data: agent } = useFetch<Agent>(`/agents/${id}`);
	const { can } = usePermissions();
	const canUpdate = can("agent", "update", id);
	// The new token is only kept in memory while it is shown
	const [authToken, setAuthToken] = useState<string | null>(null);

	async function handleRotateToken() {
		try {
			const response = await rotateAgentToken(id);
			setAuthToken(response.authToken);
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedRotateAgentToken(),
			});
		}
	}

	const inputId = `agent-auth-token-${id}`;

	return (
		<Card>
			<CardHeader>
				<CardTitle>{m.authToken()}</CardTitle>
				<CardDescription>{m.agentTokenDescription()}</CardDescription>
				{canUpdate && (
					<CardAction className="self-center">
						<ConfirmationDialog
							onConfirm={handleRotateToken}
							title={m.rotateAgentTokenTitle()}
							description={m.rotateAgentTokenDescription({ name: agent?.name ?? id })}
							confirmText={m.rotateToken()}
							triggerText={
								<>
									<KeyRound />
									{m.rotateToken()}
								</>
							}
						/>
					</CardAction>
				)}
			</CardHeader>
			{!canUpdate && (
				<CardContent>
					<div className="flex items-start gap-3 text-sm text-muted-foreground">
						<ShieldAlert className="mt-0.5 size-4 shrink-0" />
						<p>{m.agentTokenNoPermission()}</p>
					</div>
				</CardContent>
			)}
			{authToken && (
				<>
					<Separator />
					<CardContent className="flex max-w-2xl flex-col gap-4">
						<SuccessAlert title={m.agentTokenRotated()} description={m.copyTokenNow()} />
						<Field>
							<FieldLabel htmlFor={inputId}>{m.authToken()}</FieldLabel>
							<div className="flex items-center gap-2">
								<Input id={inputId} value={authToken} readOnly className="font-mono" />
								<CopyButton text={authToken} title={m.copyAgentAuthToken()} />
							</div>
							<FieldDescription>{m.agentTokenRotatedHint()}</FieldDescription>
						</Field>
						<Button type="button" className="self-start" onClick={() => setAuthToken(null)}>
							{m.done()}
						</Button>
					</CardContent>
				</>
			)}
		</Card>
	);
}

import { useState } from "react";
import { ArrowRight, Check, Circle, CircleCheck, Loader2Icon, OctagonAlert } from "lucide-react";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogFooter,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
	CodeBlock,
	CodeBlockActions,
	CodeBlockContent,
	CodeBlockCopyButton,
	CodeBlockLine,
} from "@/components/ui/code-block";
import { toast } from "@/components/ui/toast";
import {
	agentImageAtVersion,
	AgentStatus,
	AgentVersionStatus,
	isAgentUpdateRunning,
	upgradeAgent,
	type Agent,
	type AgentUpdateManualReason,
} from "@/lib/agents";
import { useFetch } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { cn } from "@/lib/utils";

const recoveryCommands = [
	"docker ps -a --filter label=dev.orcacd.updater",
	"docker logs $(docker ps -aq --filter label=dev.orcacd.updater)",
	"docker compose up -d",
].join("\n");

const composeCommands = "docker compose pull\ndocker compose up -d";

function Snippet({ value }: { value: string }) {
	return (
		<CodeBlock size="sm">
			<CodeBlockActions>
				<CodeBlockCopyButton value={value} />
			</CodeBlockActions>
			<CodeBlockContent className="max-h-48">
				{value.split("\n").map((line, index) => (
					<CodeBlockLine key={index}>{line}</CodeBlockLine>
				))}
			</CodeBlockContent>
		</CodeBlock>
	);
}

function manualDescription(reason: AgentUpdateManualReason, version: string): string {
	switch (reason) {
		case "pinned":
			return m.agentUpdateManualPinned();
		case "tag_not_covered":
			return m.agentUpdateManualTagNotCovered({ version });
		case "unsupported":
			return m.agentUpdateManualUnsupported();
		case "not_compose":
			return m.agentUpdateManualNotCompose();
		case "disabled":
			return m.agentUpdateManualDisabled();
		case "agent_too_old":
			return m.agentUpdateManualAgentTooOld();
	}
}

function manualSteps(reason: AgentUpdateManualReason, image: string): string[] {
	switch (reason) {
		case "pinned":
		case "tag_not_covered":
			return [`image: ${image}`, composeCommands];
		case "unsupported":
		case "not_compose":
			return [`docker pull ${image}`];
		case "disabled":
		case "agent_too_old":
			return [composeCommands];
	}
}

type StepState = "done" | "active" | "pending";

function Step({ label, state }: { label: string; state: StepState }) {
	return (
		<li
			aria-current={state === "active" ? "step" : undefined}
			className={cn(
				"flex items-center gap-2 text-sm",
				state === "pending" && "text-muted-foreground",
				state === "active" && "font-medium",
			)}
		>
			{state === "done" ? (
				<Check className="size-4 shrink-0 text-emerald-600 dark:text-emerald-400" aria-hidden />
			) : state === "active" ? (
				<Loader2Icon className="size-4 shrink-0 motion-safe:animate-spin" aria-hidden />
			) : (
				<Circle className="size-4 shrink-0" aria-hidden />
			)}
			{label}
		</li>
	);
}

function Progress({ agent, version }: { agent: Agent; version: string }) {
	const { state } = agent.update;
	const reconnecting = state === "replacing" && agent.status === AgentStatus.Offline;
	const steps: StepState[] =
		state === "succeeded"
			? ["done", "done", "done"]
			: reconnecting
				? ["done", "done", "active"]
				: state === "replacing"
					? ["done", "active", "pending"]
					: ["active", "pending", "pending"];

	return (
		<div className="flex flex-col gap-3">
			<ol className="flex flex-col gap-2 rounded-lg border p-3" aria-live="polite">
				<Step label={m.agentUpdateStepPull()} state={steps[0]} />
				<Step label={m.agentUpdateStepReplace()} state={steps[1]} />
				<Step label={m.agentUpdateStepReconnect({ version })} state={steps[2]} />
			</ol>
			<p className="text-sm text-muted-foreground">{m.agentUpdateRunningHint()}</p>
		</div>
	);
}

function Versions({ agent, version }: { agent: Agent; version: string }) {
	return (
		<dl className="flex flex-col gap-2 rounded-lg border p-3 text-sm">
			{agent.update.imageRef ? (
				<div className="flex items-center justify-between gap-4">
					<dt className="text-muted-foreground">{m.agentUpdateImage()}</dt>
					<dd className="min-w-0 truncate font-mono text-xs" title={agent.update.imageRef}>
						{agent.update.imageRef}
					</dd>
				</div>
			) : null}
			<div className="flex items-center justify-between gap-4">
				<dt className="text-muted-foreground">{m.agentUpdateVersion()}</dt>
				<dd className="flex items-center gap-2">
					<Badge variant="outline">{agent.version ?? m.unknown()}</Badge>
					<ArrowRight className="size-3.5 text-muted-foreground" aria-hidden />
					<Badge>{version}</Badge>
				</dd>
			</div>
		</dl>
	);
}

type View = "running" | "succeeded" | "failed" | "manual" | "ready" | "upToDate";

function viewOf(agent: Agent): View {
	const { update } = agent;
	if (isAgentUpdateRunning(agent)) {
		return "running";
	}
	if (update.state === "succeeded" && update.availableVersion === null) {
		return "succeeded";
	}
	if (update.availableVersion === null) {
		return "upToDate";
	}
	if (update.state === "failed" && update.targetVersion === update.availableVersion) {
		return "failed";
	}
	return update.manualReason ? "manual" : "ready";
}

export default function AgentUpdateDialog({
	agent: listedAgent,
	open,
	onOpenChange,
}: {
	agent: Agent;
	open: boolean;
	onOpenChange: (open: boolean) => void;
}) {
	const { can } = usePermissions();
	const [isStarting, setIsStarting] = useState(false);
	const { data: liveAgent, mutate } = useFetch<Agent>(open ? `/agents/${listedAgent.id}` : null);
	const agent = liveAgent ?? listedAgent;
	const { update } = agent;

	const view = viewOf(agent);
	const version = update.targetVersion ?? update.availableVersion ?? agent.version ?? "";
	const offered = update.availableVersion ?? version;
	const image = agentImageAtVersion(update.imageRef, offered);
	const canUpgrade = can("agent", "upgrade", agent.id);
	const online = agent.status !== AgentStatus.Offline;

	async function start() {
		setIsStarting(true);
		try {
			// Revalidate, because a fast failure can reach us over SSE before this response
			await mutate(await upgradeAgent(agent.id));
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.agentUpdateStartFailed(),
			});
		} finally {
			setIsStarting(false);
		}
	}

	return (
		<ResponsiveDialog open={open} onOpenChange={onOpenChange}>
			<ResponsiveDialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-lg">
				<ResponsiveDialogHeader>
					<ResponsiveDialogTitle>{m.agentUpdateTitle({ name: agent.name })}</ResponsiveDialogTitle>
					{view === "ready" || view === "manual" ? (
						<ResponsiveDialogDescription>{m.agentUpdateDescription()}</ResponsiveDialogDescription>
					) : null}
				</ResponsiveDialogHeader>

				{view === "running" ? <Progress agent={agent} version={version} /> : null}

				{view === "succeeded" ? (
					<div role="status" className="flex flex-col items-center gap-2 py-6 text-center">
						<CircleCheck className="size-10 text-emerald-500" aria-hidden />
						<p className="font-medium">
							{m.agentUpdateSucceededTitle({ name: agent.name, version })}
						</p>
						<p className="text-sm text-muted-foreground">{m.agentUpdateSucceededDescription()}</p>
					</div>
				) : null}

				{view === "upToDate" ? (
					<p className="text-sm text-muted-foreground">{m.agentUpdateUpToDate()}</p>
				) : null}

				{view === "failed" ? (
					<div className="flex flex-col gap-3">
						<Alert variant="destructive">
							<OctagonAlert />
							<AlertTitle>{m.agentUpdateFailedTitle({ version })}</AlertTitle>
							<AlertDescription className="wrap-anywhere">
								{update.error ?? m.agentUpdateFailedNoReason()}
							</AlertDescription>
						</Alert>
						{update.log ? (
							<div className="flex flex-col gap-1.5">
								<p className="text-sm text-muted-foreground">{m.agentUpdateLogLabel()}</p>
								<CodeBlock size="sm">
									<CodeBlockContent className="max-h-48" wrap>
										{update.log.split("\n").map((line, index) => (
											<CodeBlockLine key={index}>{line}</CodeBlockLine>
										))}
									</CodeBlockContent>
								</CodeBlock>
							</div>
						) : null}
						{!online ? (
							<div className="flex flex-col gap-1.5">
								<p className="text-sm text-muted-foreground">{m.agentUpdateRecoveryLabel()}</p>
								<Snippet value={recoveryCommands} />
							</div>
						) : null}
					</div>
				) : null}

				{view === "ready" || view === "failed" ? (
					<>
						<Versions agent={agent} version={offered} />
						{agent.versionStatus === AgentVersionStatus.Incompatible ? (
							<p className="text-sm text-red-600 dark:text-red-400">
								{m.agentVersionUnsupportedDescription()}
							</p>
						) : null}
						<p className="text-xs text-muted-foreground">{m.agentUpdateDisconnectNotice()}</p>
					</>
				) : null}

				{view === "manual" && update.manualReason ? (
					<div className="flex flex-col gap-3">
						<Versions agent={agent} version={offered} />
						<Alert>
							<AlertTitle>{m.agentUpdateManualTitle()}</AlertTitle>
							<AlertDescription>
								{manualDescription(update.manualReason, offered.replace(/^v/, ""))}
							</AlertDescription>
						</Alert>
						<div className="flex flex-col gap-1.5">
							<p className="text-sm text-muted-foreground">{m.agentUpdateManualSteps()}</p>
							{manualSteps(update.manualReason, image).map((step) => (
								<Snippet key={step} value={step} />
							))}
						</div>
					</div>
				) : null}

				{(view === "ready" || view === "failed") && !canUpgrade ? (
					<p className="text-sm text-muted-foreground">{m.agentUpdateNoPermission()}</p>
				) : null}
				{(view === "ready" || view === "failed") && canUpgrade && !online ? (
					<p className="text-sm text-muted-foreground">{m.agentUpdateOffline()}</p>
				) : null}

				<ResponsiveDialogFooter>
					<Button type="button" variant="secondary" onClick={() => onOpenChange(false)}>
						{m.close()}
					</Button>
					{(view === "ready" || view === "failed") && canUpgrade ? (
						<Button type="button" disabled={!online || isStarting} onClick={start}>
							{isStarting ? <Loader2Icon className="motion-safe:animate-spin" /> : null}
							{view === "failed" ? m.tryAgain() : m.agentUpdateStart({ version: offered })}
						</Button>
					) : null}
				</ResponsiveDialogFooter>
			</ResponsiveDialogContent>
		</ResponsiveDialog>
	);
}

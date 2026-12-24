import { useState } from "react";
import { CircleArrowUp, Loader2Icon } from "lucide-react";
import AgentUpdateDialog from "@/components/agents/agent-update-dialog";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import { Button } from "@/components/ui/button";
import { hasAgentUpdate, isAgentUpdateRunning, type Agent } from "@/lib/agents";
import { m } from "@/lib/paraglide/messages";

export function AgentUpdateButton({ agent }: { agent: Agent }) {
	const [open, setOpen] = useState(false);
	const running = isAgentUpdateRunning(agent);

	return (
		<>
			{hasAgentUpdate(agent) ? (
				<Button
					type="button"
					variant="outline"
					size="xs"
					// Above the stretched link of a card
					className="relative z-10"
					onClick={() => setOpen(true)}
				>
					{running ? (
						<Loader2Icon className="motion-safe:animate-spin" aria-hidden />
					) : (
						<CircleArrowUp aria-hidden />
					)}
					{running ? m.agentUpdateRunning() : m.agentUpdateAvailable()}
				</Button>
			) : null}
			{open ? <AgentUpdateDialog agent={agent} onClose={() => setOpen(false)} /> : null}
		</>
	);
}

export function AgentUpdateMenuItem({ agent, onSelect }: { agent: Agent; onSelect: () => void }) {
	if (!hasAgentUpdate(agent)) {
		return null;
	}
	return (
		<DropdownMenuItem onClick={onSelect}>
			<CircleArrowUp />
			{m.agentUpdateMenuItem()}
		</DropdownMenuItem>
	);
}

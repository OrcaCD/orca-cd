import { Clock } from "lucide-react";
import { AgentStatus } from "@/lib/agents";
import { getCatchUpState, type Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { shortCommit } from "@/lib/utils";

/** Explains why an application does not run its latest commit yet. */
export function CatchUpBanner({ application }: { application: Application }) {
	const state = getCatchUpState(application);
	if (!state) {
		return null;
	}

	const agent = application.agentName;
	const commit = application.commit && shortCommit(application.commit);
	let title = m.catchUpQueuedTitle();
	let description = commit
		? m.catchUpQueuedDescription({ commit, agent })
		: m.catchUpQueuedDescriptionNoCommit({ agent });
	if (state === "waiting_for_reconnect") {
		title = m.catchUpPendingTitle();
		description = commit
			? m.catchUpPendingDescription({ commit, agent })
			: m.catchUpPendingDescriptionNoCommit({ agent });
	} else if (application.agentStatus === AgentStatus.Error) {
		description = commit
			? m.catchUpDockerErrorDescription({ commit, agent })
			: m.catchUpDockerErrorDescriptionNoCommit({ agent });
	}

	return (
		<div
			role="status"
			className="flex items-start gap-3 rounded-xl border border-amber-500/40 bg-amber-500/5 p-4"
		>
			<Clock className="mt-0.5 size-4 shrink-0 text-amber-700 dark:text-amber-400" />
			<div className="min-w-0 space-y-1">
				<p className="font-semibold text-amber-700 dark:text-amber-400">{title}</p>
				<p className="text-sm text-muted-foreground">{description}</p>
			</div>
		</div>
	);
}

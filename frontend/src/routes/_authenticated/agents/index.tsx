import { useMemo } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { AgentCard } from "@/components/agents/agent-card";
import { columns } from "@/components/agents/agent-columns";
import CreateAgentDialog from "@/components/agents/create-agent-dialog";
import OutdatedAgentsAlert from "@/components/agents/outdated-agents-alert";
import { ResourceListPage } from "@/components/resources/resource-list-page";
import { useAgents } from "@/lib/agents";
import { useApplications } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { groupBy } from "@/lib/utils";

export const Route = createFileRoute("/_authenticated/agents/")({
	component: AgentsPage,
	head: () => ({
		meta: [{ title: m.pageAgents() }],
	}),
});

function AgentsPage() {
	const list = useAgents();
	const { data: agents } = list;
	const { data: applications } = useApplications();
	const applicationsByAgent = useMemo(
		() => (applications ? groupBy(applications, (app) => app.agentId) : undefined),
		[applications],
	);

	return (
		<ResourceListPage
			kind="agent"
			list={list}
			texts={{
				title: m.pageAgents(),
				description: m.agentsPageDescription(),
				create: m.addAgent(),
				searchLabel: m.searchAgentsLabel(),
				searchPlaceholder: m.searchAgents(),
				loading: m.loadingAgents(),
				emptyTitle: m.noAgentsYet(),
				emptyDescription: m.noAgentsYetDescription(),
				noMatchesTitle: m.noAgentsFound(),
				noMatchesDescription: m.noAgentsFoundDescription(),
				total: (count) => m.cardScopeAgents({ count }),
			}}
			createDialog={CreateAgentDialog}
			banner={<OutdatedAgentsAlert agents={agents ?? []} />}
			renderCard={(agent) => (
				<AgentCard
					key={agent.id}
					agent={agent}
					apps={applicationsByAgent && (applicationsByAgent.get(agent.id) ?? [])}
				/>
			)}
			columns={columns}
			initialVisibility={{ createdAt: false, updatedAt: false }}
		/>
	);
}

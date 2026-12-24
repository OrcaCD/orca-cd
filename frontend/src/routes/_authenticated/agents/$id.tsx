import { createFileRoute } from "@tanstack/react-router";
import { Info, KeyRound, Settings } from "lucide-react";
import { ResourceDetailLayout, type ResourcePageGroup } from "@/components/sidebar-layout";
import { useAgent } from "@/lib/agents";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/agents/$id")({
	component: AgentLayout,
});

const pageGroups: ResourcePageGroup[] = [
	{
		title: () => m.management(),
		pages: [{ title: () => m.details(), icon: Info, to: "/agents/$id/details" }],
	},
	{
		title: () => m.settings(),
		pages: [
			{ title: () => m.general(), icon: Settings, to: "/agents/$id/settings/general" },
			{ title: () => m.authToken(), icon: KeyRound, to: "/agents/$id/settings/token" },
		],
	},
];

function AgentLayout() {
	const { id } = Route.useParams();
	const { data: agent, error } = useAgent(id);

	return (
		<ResourceDetailLayout
			kind="agent"
			id={id}
			resource={agent}
			error={error}
			errorTexts={{
				notFound: m.agentNotFoundTitle(),
				notFoundDescription: m.agentNotFoundDescription(),
				back: m.agentBackToAgents(),
				failed: m.agentDetailsLoadFailed(),
			}}
			groups={pageGroups}
		/>
	);
}

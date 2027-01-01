import CreateAgentDialog from "@/components/agents/create-agent-dialog";
import { PageContainer, PageHeader } from "@/components/page-header";
import {
	EmptyState,
	ResourceGrid,
	ResourceGridSkeleton,
	ResourceTableSkeleton,
} from "@/components/resources/collection-states";
import { ResourceToolbar } from "@/components/resource-toolbar";
import { useFetch } from "@/lib/api";
import { createFileRoute } from "@tanstack/react-router";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { useDeferredValue, useMemo, useRef, useState } from "react";
import { Plus, Server } from "lucide-react";
import { Button } from "@/components/ui/button";
import { AgentCard } from "@/components/agents/agent-card";
import type { Agent } from "@/lib/agents";
import type { ApplicationListItem } from "@/lib/applications";
import { groupBy, toSearchableText } from "@/lib/utils";
import { ResourceTable } from "@/components/tables/resource-table";
import { columns } from "@/components/agents/agent-columns";
import OutdatedAgentsAlert from "@/components/agents/outdated-agents-alert";
import { usePreferredLayout } from "@/lib/layout-preference";
import { useSharedDialog } from "@/hooks/use-shared-dialog";

export const Route = createFileRoute("/_authenticated/agents/")({
	component: RouteComponent,
	head: () => ({
		meta: [
			{
				title: m.pageAgents(),
			},
		],
	}),
});

function RouteComponent() {
	const { data, isLoading } = useFetch<Agent[]>("/agents");
	const { data: applications } = useFetch<ApplicationListItem[]>("/applications");
	const applicationsByAgent = useMemo(
		() => (applications ? groupBy(applications, (app) => app.agentId) : undefined),
		[applications],
	);

	const { preferredLayout: viewMode, setPreferredLayout: setViewMode } = usePreferredLayout();
	const [searchQuery, setSearchQuery] = useState("");
	const searchInputRef = useRef<HTMLInputElement>(null);
	// The empty state disappears as soon as the first agent exists, the setup dialog has to stay.
	const {
		fallbackRef: addAgentRef,
		triggerProps: addAgentTrigger,
		openFrom: openAddAgent,
		dialogProps: addAgentDialog,
	} = useSharedDialog();
	const { can } = usePermissions();
	const canCreate = can("agent", "create");

	const deferredSearchQuery = useDeferredValue(searchQuery);
	const filteredAgents = useMemo(() => {
		const query = deferredSearchQuery.trim().toLowerCase();

		if (!query) {
			return data ?? [];
		}

		return (
			data?.filter((agent) => {
				const searchableAgent = {
					...agent,
					status: agent.status,
				};

				return toSearchableText(searchableAgent).includes(query);
			}) ?? []
		);
	}, [data, deferredSearchQuery]);

	return (
		<PageContainer>
			<PageHeader
				title={m.pageAgents()}
				description={m.agentsPageDescription()}
				actions={
					canCreate && (
						<Button {...addAgentTrigger} ref={addAgentRef} onClick={openAddAgent}>
							<Plus />
							{m.addAgent()}
						</Button>
					)
				}
			/>
			{canCreate && <CreateAgentDialog {...addAgentDialog} />}

			<OutdatedAgentsAlert agents={data ?? []} />

			<div className="space-y-4">
				{(data?.length !== 0 || searchQuery.length > 0) && (
					<ResourceToolbar
						viewMode={viewMode}
						setViewMode={setViewMode}
						value={searchQuery}
						onChange={setSearchQuery}
						inputRef={searchInputRef}
						label={m.searchAgentsLabel()}
						placeholder={m.searchAgents()}
					/>
				)}

				{isLoading ? (
					viewMode === "grid" ? (
						<ResourceGridSkeleton kind="agent" label={m.loadingAgents()} />
					) : (
						<ResourceTableSkeleton label={m.loadingAgents()} />
					)
				) : data?.length === 0 ? (
					<EmptyState
						icon={Server}
						title={m.noAgentsYet()}
						description={m.noAgentsYetDescription()}
						action={
							canCreate && (
								<Button {...addAgentTrigger} onClick={openAddAgent}>
									<Plus />
									{m.addAgent()}
								</Button>
							)
						}
					/>
				) : filteredAgents.length === 0 ? (
					<EmptyState
						variant="noMatches"
						title={m.noAgentsFound()}
						description={m.noAgentsFoundDescription()}
						action={
							<Button
								variant="outline"
								onClick={() => {
									setSearchQuery("");
									searchInputRef.current?.focus();
								}}
							>
								{m.searchClear()}
							</Button>
						}
					/>
				) : viewMode === "grid" ? (
					<ResourceGrid>
						{filteredAgents.map((agent) => (
							<AgentCard
								key={agent.id}
								agent={agent}
								apps={applicationsByAgent && (applicationsByAgent.get(agent.id) ?? [])}
							/>
						))}
					</ResourceGrid>
				) : (
					<ResourceTable
						columns={columns}
						data={filteredAgents}
						initialVisibility={{ createdAt: false, updatedAt: false }}
						total={m.cardScopeAgents({ count: filteredAgents.length })}
					/>
				)}
			</div>
		</PageContainer>
	);
}

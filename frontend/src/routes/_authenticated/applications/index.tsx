import type { ApplicationListItem } from "@/lib/applications";
import { EmptyState } from "@/components/empty-state";
import { PageContainer, PageHeader } from "@/components/page-header";
import {
	ResourceGrid,
	ResourceGridSkeleton,
	ResourceTableSkeleton,
} from "@/components/resources/collection-states";
import { Button } from "@/components/ui/button";
import { Container, Plus } from "lucide-react";
import { ResourceToolbar } from "@/components/resource-toolbar";
import type { Agent } from "@/lib/agents";
import { createFileRoute } from "@tanstack/react-router";
import { useDeferredValue, useMemo, useRef, useState } from "react";
import { z } from "zod";
import { ResourceTable } from "@/components/tables/resource-table";
import { columns } from "@/components/applications/application-columns";
import { ApplicationCard } from "@/components/applications/application-card";
import { useFetch } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import { statusDotClass } from "@/lib/status-tone";
import { usePermissions } from "@/lib/permissions";
import { usePreferredLayout } from "@/lib/layout-preference";
import UpsertApplicationDialog from "@/components/applications/create-application-dialog";
import { useSharedDialog } from "@/hooks/use-shared-dialog";
import {
	fleetCategories,
	fleetCategoryConfig,
	getFleetCategory,
	type FleetCategory,
} from "@/lib/fleet";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { cn } from "@/lib/utils";

const applicationsSearchSchema = z.object({
	status: z.enum(fleetCategories).optional(),
	agent: z.string().optional(),
});

const allStatuses = "all";
const allAgents = "all";

export const Route = createFileRoute("/_authenticated/applications/")({
	component: ApplicationsPage,
	validateSearch: (search) => applicationsSearchSchema.safeParse(search).data ?? {},
	head: () => ({
		meta: [
			{
				title: m.pageApplications(),
			},
		],
	}),
});

function ApplicationsPage() {
	const { preferredLayout: viewMode, setPreferredLayout: setViewMode } = usePreferredLayout();
	const [searchQuery, setSearchQuery] = useState("");
	const searchInputRef = useRef<HTMLInputElement>(null);
	// The list replaces the empty state as soon as an application exists, the dialog has to stay.
	const {
		mainTriggerProps: addApplicationMainTrigger,
		triggerProps: addApplicationTrigger,
		dialogProps: addApplicationDialog,
	} = useSharedDialog();
	const { can } = usePermissions();
	const canCreate = can("application", "create");
	const { status, agent } = Route.useSearch();
	const navigate = Route.useNavigate();

	const { data, isLoading } = useFetch<ApplicationListItem[]>("/applications");
	const { data: agents } = useFetch<Agent[]>("/agents");

	const statusItems: { value: FleetCategory | typeof allStatuses; label: string }[] = [
		{ value: allStatuses, label: m.applicationsFilterAllStatuses() },
		...fleetCategories.map((category) => ({
			value: category,
			label: fleetCategoryConfig[category].label(),
		})),
	];
	const agentItems = [
		{ value: allAgents, label: m.applicationsFilterAllAgents() },
		...(agents ?? []).map((item) => ({ value: item.id, label: item.name })),
	];

	const hasFilters = Boolean(status || agent);
	const clearFilters = () => {
		setSearchQuery("");
		void navigate({ search: {}, replace: true });
		searchInputRef.current?.focus();
	};

	// The list filters behind the input, so typing stays responsive with many applications.
	const query = useDeferredValue(searchQuery).toLowerCase();
	const filteredApps = useMemo(
		() =>
			data?.filter((app) => {
				if (status && getFleetCategory(app) !== status) {
					return false;
				}
				if (agent && app.agentId !== agent) {
					return false;
				}
				return (
					app.name.toLowerCase().includes(query) ||
					app.repositoryName.toLowerCase().includes(query) ||
					app.branch.toLowerCase().includes(query) ||
					app.path.toLowerCase().includes(query) ||
					app.agentName.toLowerCase().includes(query) ||
					app.commit.toLowerCase().includes(query)
				);
			}) ?? [],
		[data, status, agent, query],
	);

	return (
		<PageContainer>
			<PageHeader
				title={m.pageApplications()}
				description={m.applicationsPageDescription()}
				actions={
					canCreate && (
						<Button {...addApplicationMainTrigger}>
							<Plus />
							{m.newApplication()}
						</Button>
					)
				}
			/>
			{canCreate && <UpsertApplicationDialog application={null} {...addApplicationDialog} />}
			<div className="space-y-4">
				{(data?.length !== 0 || hasFilters || searchQuery.length > 0) && (
					<ResourceToolbar
						layout={viewMode}
						setLayout={setViewMode}
						value={searchQuery}
						onChange={setSearchQuery}
						inputRef={searchInputRef}
						label={m.searchApplicationsLabel()}
						placeholder={m.searchApplications()}
					>
						<Select
							value={status ?? allStatuses}
							onValueChange={(value) => {
								void navigate({
									search: (prev) => ({
										...prev,
										status: fleetCategories.find((category) => category === value),
									}),
									replace: true,
								});
							}}
							items={statusItems}
						>
							<SelectTrigger
								className="min-w-0 flex-1 md:w-44 md:flex-none"
								aria-label={m.applicationsFilterStatus()}
							>
								<SelectValue />
							</SelectTrigger>
							<SelectContent alignItemWithTrigger={false}>
								{statusItems.map((item) => (
									<SelectItem key={item.value} value={item.value}>
										{item.value !== allStatuses ? (
											<span
												className={cn(
													"size-1.5 shrink-0 self-center rounded-full",
													statusDotClass[fleetCategoryConfig[item.value].tone],
												)}
											/>
										) : null}
										{item.label}
									</SelectItem>
								))}
							</SelectContent>
						</Select>
						{agents && (agents.length > 1 || agent) ? (
							<Select
								value={agent ?? allAgents}
								onValueChange={(value) => {
									void navigate({
										search: (prev) => ({
											...prev,
											agent: value === allAgents ? undefined : (value ?? undefined),
										}),
										replace: true,
									});
								}}
								items={agentItems}
							>
								<SelectTrigger
									className="min-w-0 flex-1 md:w-44 md:flex-none"
									aria-label={m.applicationsFilterAgent()}
								>
									<SelectValue />
								</SelectTrigger>
								<SelectContent alignItemWithTrigger={false}>
									{agentItems.map((item) => (
										<SelectItem key={item.value} value={item.value}>
											{item.label}
										</SelectItem>
									))}
								</SelectContent>
							</Select>
						) : null}
					</ResourceToolbar>
				)}
				{isLoading ? (
					viewMode === "grid" ? (
						<ResourceGridSkeleton kind="application" label={m.loadingApplications()} />
					) : (
						<ResourceTableSkeleton label={m.loadingApplications()} />
					)
				) : data?.length === 0 ? (
					<EmptyState
						icon={Container}
						title={m.noApplicationsYet()}
						description={m.noApplicationsYetDescription()}
						action={
							canCreate && (
								<Button {...addApplicationTrigger}>
									<Plus />
									{m.newApplication()}
								</Button>
							)
						}
					/>
				) : data && filteredApps.length === 0 ? (
					<EmptyState
						variant="noMatches"
						title={m.noApplicationsFound()}
						description={
							hasFilters
								? m.noApplicationsFoundFilteredDescription()
								: m.noApplicationsFoundDescription()
						}
						action={
							<Button variant="outline" onClick={clearFilters}>
								{hasFilters ? m.filtersClear() : m.searchClear()}
							</Button>
						}
					/>
				) : viewMode === "grid" ? (
					<ResourceGrid>
						{filteredApps.map((app) => (
							<ApplicationCard key={app.id} app={app} />
						))}
					</ResourceGrid>
				) : (
					<ResourceTable
						columns={columns}
						data={filteredApps}
						initialVisibility={{ branch: false, path: false, commit: false }}
						total={m.cardScopeApplications({ count: filteredApps.length })}
					/>
				)}
			</div>
		</PageContainer>
	);
}

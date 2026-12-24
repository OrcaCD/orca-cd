import { type ReactNode, useCallback } from "react";
import { createFileRoute } from "@tanstack/react-router";
import { z } from "zod";
import { ApplicationCard } from "@/components/applications/application-card";
import { columns } from "@/components/applications/application-columns";
import CreateApplicationDialog from "@/components/applications/create-application-dialog";
import { ResourceListPage } from "@/components/resources/resource-list-page";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { useAgents } from "@/lib/agents";
import { type ApplicationListItem, useApplications } from "@/lib/applications";
import { fleetCategories, fleetCategoryConfig, getFleetCategory } from "@/lib/fleet";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";
import { statusDotClass } from "@/lib/status-tone";

const applicationsSearchSchema = z.object({
	status: z.enum(fleetCategories).optional(),
	agent: z.string().optional(),
});

export const Route = createFileRoute("/_authenticated/applications/")({
	component: ApplicationsPage,
	validateSearch: (search) => applicationsSearchSchema.safeParse(search).data ?? {},
	head: () => ({
		meta: [{ title: m.pageApplications() }],
	}),
});

function searchText(app: ApplicationListItem): string {
	return [app.name, app.repositoryName, app.branch, app.path, app.agentName, app.commit].join("\n");
}

function ApplicationsPage() {
	const { status, agent } = Route.useSearch();
	const navigate = Route.useNavigate();
	const list = useApplications();
	const { data: agents } = useAgents();

	const matches = useCallback(
		(app: ApplicationListItem) =>
			(!status || getFleetCategory(app) === status) && (!agent || app.agentId === agent),
		[status, agent],
	);

	return (
		<ResourceListPage
			kind="application"
			list={list}
			texts={{
				title: m.pageApplications(),
				description: m.applicationsPageDescription(),
				create: m.newApplication(),
				searchLabel: m.searchApplicationsLabel(),
				searchPlaceholder: m.searchApplications(),
				loading: m.loadingApplications(),
				emptyTitle: m.noApplicationsYet(),
				emptyDescription: m.noApplicationsYetDescription(),
				noMatchesTitle: m.noApplicationsFound(),
				noMatchesDescription: m.noApplicationsFoundDescription(),
				total: (count) => m.cardScopeApplications({ count }),
			}}
			createDialog={CreateApplicationDialog}
			searchText={searchText}
			filters={{
				active: Boolean(status || agent),
				matches,
				noMatchesDescription: m.noApplicationsFoundFilteredDescription(),
				clear: () => void navigate({ search: {}, replace: true }),
				controls: (
					<>
						<FilterSelect
							label={m.applicationsFilterStatus()}
							allLabel={m.applicationsFilterAllStatuses()}
							value={status}
							onChange={(value) =>
								void navigate({
									search: (prev) => ({
										...prev,
										status: fleetCategories.find((category) => category === value),
									}),
									replace: true,
								})
							}
							options={fleetCategories.map((category) => ({
								value: category,
								label: fleetCategoryConfig[category].label(),
								icon: (
									<span
										className={cn(
											"size-1.5 shrink-0 self-center rounded-full",
											statusDotClass[fleetCategoryConfig[category].tone],
										)}
									/>
								),
							}))}
						/>
						{agents && (agents.length > 1 || agent) ? (
							<FilterSelect
								label={m.applicationsFilterAgent()}
								allLabel={m.applicationsFilterAllAgents()}
								value={agent}
								onChange={(value) =>
									void navigate({
										search: (prev) => ({ ...prev, agent: value }),
										replace: true,
									})
								}
								options={agents.map((item) => ({ value: item.id, label: item.name }))}
							/>
						) : null}
					</>
				),
			}}
			renderCard={(app) => <ApplicationCard key={app.id} app={app} />}
			columns={columns}
			initialVisibility={{ branch: false, path: false, commit: false }}
		/>
	);
}

const all = "all";

function FilterSelect({
	label,
	allLabel,
	value,
	onChange,
	options,
}: {
	label: string;
	allLabel: string;
	value: string | undefined;
	onChange: (value: string | undefined) => void;
	options: { value: string; label: string; icon?: ReactNode }[];
}) {
	const items = [{ value: all, label: allLabel, icon: null }, ...options];

	return (
		<Select
			value={value ?? all}
			onValueChange={(next) => onChange(next === all ? undefined : (next ?? undefined))}
			items={items}
		>
			<SelectTrigger className="min-w-0 flex-1 md:w-44 md:flex-none" aria-label={label}>
				<SelectValue />
			</SelectTrigger>
			<SelectContent alignItemWithTrigger={false}>
				{items.map((item) => (
					<SelectItem key={item.value} value={item.value}>
						{item.icon}
						{item.label}
					</SelectItem>
				))}
			</SelectContent>
		</Select>
	);
}

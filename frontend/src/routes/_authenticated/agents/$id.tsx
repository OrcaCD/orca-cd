import { createFileRoute, Link, Outlet, useRouterState } from "@tanstack/react-router";
import { Info, KeyRound, Server, Settings } from "lucide-react";
import ErrorAlert from "@/components/alerts/error-alert";
import { EmptyState } from "@/components/empty-state";
import {
	SidebarLayout,
	ResourceSidebar,
	type ResourceGroup,
	isActivePath,
} from "@/components/sidebar-layout";
import {
	BreadcrumbItem,
	BreadcrumbLink,
	BreadcrumbPage,
	BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { buttonVariants } from "@/components/ui/button";
import type { Agent } from "@/lib/agents";
import { ApiError, useFetch } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/agents/$id")({
	component: AgentLayout,
});

const sidebarGroups: ResourceGroup[] = [
	{
		title: () => m.management(),
		children: [{ title: () => m.details(), icon: Info, to: "/agents/$id/details" }],
	},
	{
		title: () => m.settings(),
		children: [
			{ title: () => m.general(), icon: Settings, to: "/agents/$id/settings/general" },
			{ title: () => m.authToken(), icon: KeyRound, to: "/agents/$id/settings/token" },
		],
	},
];

function AgentLayout() {
	const { id } = Route.useParams();
	const { data: agent, error } = useFetch<Agent>(`/agents/${id}`);
	const pathname = useRouterState({ select: (state) => state.location.pathname });

	const currentPage = sidebarGroups
		.flatMap((group) => group.children)
		.find((item) => isActivePath(pathname, item.to, id));
	const onDetails = currentPage?.to === "/agents/$id/details";
	const agentName = agent?.name ?? id;

	return (
		<SidebarLayout
			sidebar={<ResourceSidebar groups={sidebarGroups} pathname={pathname} id={id} />}
			breadcrumb={
				<>
					<BreadcrumbItem>
						<BreadcrumbLink render={<Link to="/agents">{m.pageAgents()}</Link>} />
					</BreadcrumbItem>
					<BreadcrumbSeparator />
					<BreadcrumbItem>
						{onDetails ? (
							<BreadcrumbPage>{agentName}</BreadcrumbPage>
						) : (
							<BreadcrumbLink
								render={
									<Link to="/agents/$id/details" params={{ id }}>
										{agentName}
									</Link>
								}
							/>
						)}
					</BreadcrumbItem>
					{currentPage && !onDetails && (
						<>
							<BreadcrumbSeparator />
							<BreadcrumbItem>
								<BreadcrumbPage>{currentPage.title()}</BreadcrumbPage>
							</BreadcrumbItem>
						</>
					)}
				</>
			}
		>
			{error && !agent ? (
				error instanceof ApiError && (error.status === 404 || error.status === 403) ? (
					<EmptyState
						icon={Server}
						title={m.agentNotFoundTitle()}
						description={m.agentNotFoundDescription()}
						action={
							<Link to="/agents" className={buttonVariants({ variant: "outline" })}>
								{m.agentBackToAgents()}
							</Link>
						}
					/>
				) : (
					<ErrorAlert
						title={m.agentDetailsLoadFailed()}
						description={error instanceof Error ? error.message : String(error)}
					/>
				)
			) : (
				<Outlet />
			)}
		</SidebarLayout>
	);
}

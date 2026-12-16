import { createFileRoute, Link, Outlet, useRouterState } from "@tanstack/react-router";
import { Info, KeyRound, Server, Settings, type LucideIcon } from "lucide-react";
import ErrorAlert from "@/components/alerts/error-alert";
import { EmptyState } from "@/components/empty-state";
import { SidebarLayout, sidebarMenuButtonClass } from "@/components/sidebar-layout";
import {
	BreadcrumbItem,
	BreadcrumbLink,
	BreadcrumbPage,
	BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { buttonVariants } from "@/components/ui/button";
import {
	SidebarGroup,
	SidebarGroupContent,
	SidebarGroupLabel,
	SidebarMenu,
	SidebarMenuButton,
	SidebarMenuItem,
	useSidebar,
} from "@/components/ui/sidebar";
import type { Agent } from "@/lib/agents";
import { ApiError, useFetch } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";

export const Route = createFileRoute("/_authenticated/agents/$id")({
	component: AgentLayout,
});

type SidebarChild = {
	title: () => string;
	icon: LucideIcon;
	to: "/agents/$id/details" | "/agents/$id/settings/general" | "/agents/$id/settings/token";
};

const sidebarGroups: { title: () => string; children: SidebarChild[] }[] = [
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

function isActivePath(pathname: string, to: string, id: string) {
	const path = to.replace("$id", id);
	return pathname === path || pathname.startsWith(`${path}/`);
}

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
			sidebar={sidebarGroups.map((group) => (
				<SidebarGroup key={group.title()}>
					<SidebarGroupLabel>{group.title()}</SidebarGroupLabel>
					<SidebarGroupContent>
						<SidebarMenu>
							{group.children.map((item) => (
								<SidebarItem key={item.to} item={item} pathname={pathname} id={id} />
							))}
						</SidebarMenu>
					</SidebarGroupContent>
				</SidebarGroup>
			))}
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

function SidebarItem({ item, pathname, id }: { item: SidebarChild; pathname: string; id: string }) {
	const { isMobile, setOpenMobile } = useSidebar();
	const Icon = item.icon;

	return (
		<SidebarMenuItem className="mb-0.5">
			<SidebarMenuButton
				isActive={isActivePath(pathname, item.to, id)}
				className={sidebarMenuButtonClass}
				render={
					<Link to={item.to} params={{ id }} onClick={() => isMobile && setOpenMobile(false)}>
						<Icon className="h-4 w-4" />
						<span>{item.title()}</span>
					</Link>
				}
			/>
		</SidebarMenuItem>
	);
}

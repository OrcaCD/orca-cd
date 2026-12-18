import { createFileRoute, Link, Outlet, useRouterState } from "@tanstack/react-router";
import { FileKey, GitBranch, Info, KeyRound, RefreshCw, type LucideIcon } from "lucide-react";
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
import { ApiError, useFetch } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import type { Repository } from "@/lib/repositories";

export const Route = createFileRoute("/_authenticated/repositories/$id")({
	component: RepositoryLayout,
});

type SidebarChild = {
	title: () => string;
	icon: LucideIcon;
	to:
		| "/repositories/$id/details"
		| "/repositories/$id/settings/auth"
		| "/repositories/$id/settings/sync"
		| "/repositories/$id/settings/signing";
};

const sidebarGroups: { title: () => string; children: SidebarChild[] }[] = [
	{
		title: () => m.management(),
		children: [{ title: () => m.details(), icon: Info, to: "/repositories/$id/details" }],
	},
	{
		title: () => m.settings(),
		children: [
			{
				title: () => m.editRepositoryAuthShort(),
				icon: KeyRound,
				to: "/repositories/$id/settings/auth",
			},
			{
				title: () => m.editRepositorySyncShort(),
				icon: RefreshCw,
				to: "/repositories/$id/settings/sync",
			},
			{
				title: () => m.editRepositorySigningShort(),
				icon: FileKey,
				to: "/repositories/$id/settings/signing",
			},
		],
	},
];

function isActivePath(pathname: string, to: string, id: string) {
	const path = to.replace("$id", id);
	return pathname === path || pathname.startsWith(`${path}/`);
}

function RepositoryLayout() {
	const { id } = Route.useParams();
	const { data: repository, error } = useFetch<Repository>(`/repositories/${id}`);
	const pathname = useRouterState({ select: (state) => state.location.pathname });

	const currentPage = sidebarGroups
		.flatMap((group) => group.children)
		.find((item) => isActivePath(pathname, item.to, id));
	const onDetails = currentPage?.to === "/repositories/$id/details";
	const repositoryName = repository?.name ?? id;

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
						<BreadcrumbLink render={<Link to="/repositories">{m.pageRepositories()}</Link>} />
					</BreadcrumbItem>
					<BreadcrumbSeparator />
					<BreadcrumbItem>
						{onDetails ? (
							<BreadcrumbPage>{repositoryName}</BreadcrumbPage>
						) : (
							<BreadcrumbLink
								render={
									<Link to="/repositories/$id/details" params={{ id }}>
										{repositoryName}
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
			{error && !repository ? (
				error instanceof ApiError && (error.status === 404 || error.status === 403) ? (
					<EmptyState
						icon={GitBranch}
						title={m.repositoryNotFoundTitle()}
						description={m.repositoryNotFoundDescription()}
						action={
							<Link to="/repositories" className={buttonVariants({ variant: "outline" })}>
								{m.repositoryBackToRepositories()}
							</Link>
						}
					/>
				) : (
					<ErrorAlert
						title={m.repositoryDetailsLoadFailed()}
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

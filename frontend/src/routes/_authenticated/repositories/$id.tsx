import { createFileRoute, Link, Outlet, useRouterState } from "@tanstack/react-router";
import { FileKey, GitBranch, Info, KeyRound, RefreshCw } from "lucide-react";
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
import { ApiError, useFetch } from "@/lib/api";
import { m } from "@/lib/paraglide/messages";
import type { Repository } from "@/lib/repositories";

export const Route = createFileRoute("/_authenticated/repositories/$id")({
	component: RepositoryLayout,
});

const sidebarGroups: ResourceGroup[] = [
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
			sidebar={<ResourceSidebar groups={sidebarGroups} pathname={pathname} id={id} />}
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

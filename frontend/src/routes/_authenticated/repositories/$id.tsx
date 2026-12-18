import {
	BreadcrumbItem,
	BreadcrumbLink,
	BreadcrumbSeparator,
	BreadcrumbPage,
} from "@/components/ui/breadcrumb";
import {
	SidebarLayout,
	ResourceSidebar,
	type ResourceGroup,
	isActivePath,
} from "@/components/sidebar-layout";
import { useFetch } from "@/lib/api";
import type { Repository } from "@/lib/repositories";
import { m } from "@/lib/paraglide/messages";
import { createFileRoute, Link, Outlet, useRouterState } from "@tanstack/react-router";
import { FileKey, KeyRound, RefreshCw } from "lucide-react";

export const Route = createFileRoute("/_authenticated/repositories/$id")({
	component: RepositorySettingsLayout,
});

const sidebarItems: ResourceGroup["children"] = [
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
];

const sidebarGroups = [{ title: () => m.repositorySettings(), children: sidebarItems }];

function RepositorySettingsLayout() {
	const { id } = Route.useParams();
	const { data: repository } = useFetch<Repository>(`/repositories/${id}`);
	const pathname = useRouterState({ select: (state) => state.location.pathname });

	const currentPage = sidebarItems.find((item) => isActivePath(pathname, item.to, id));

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
						<BreadcrumbPage>{repository?.name ?? id}</BreadcrumbPage>
					</BreadcrumbItem>
					{currentPage && (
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
			<Outlet />
		</SidebarLayout>
	);
}

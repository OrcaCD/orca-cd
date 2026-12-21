import {
	BreadcrumbItem,
	BreadcrumbLink,
	BreadcrumbSeparator,
	BreadcrumbPage,
} from "@/components/ui/breadcrumb";
import { ComposeWarningsBanner } from "@/components/applications/compose-warnings-banner";
import { SidebarLayout, ResourceSidebar, type ResourceGroup } from "@/components/sidebar-layout";
import { useFetch } from "@/lib/api";
import type { Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { createFileRoute, Link, Outlet, useRouterState } from "@tanstack/react-router";
import {
	Activity,
	History,
	Info,
	Settings,
	ImageDown,
	Braces,
	RotateCcw,
	Container,
} from "lucide-react";

export const Route = createFileRoute("/_authenticated/applications/$id")({
	component: ApplicationsLayout,
});

const sidebarGroups: ResourceGroup[] = [
	{
		title: () => m.management(),
		children: [
			{
				title: () => m.details(),
				icon: Info,
				to: "/applications/$id/details",
			},
			{
				title: () => m.healthTitle(),
				icon: Activity,
				to: "/applications/$id/health",
			},
			{
				title: () => m.monitoringTitle(),
				icon: Container,
				to: "/applications/$id/monitoring",
			},
			{
				title: () => m.applicationHistory(),
				icon: History,
				to: "/applications/$id/history",
			},
		],
	},
	{
		title: () => m.settings(),
		children: [
			{
				title: () => m.general(),
				icon: Settings,
				to: "/applications/$id/settings/general",
			},
			{
				title: () => m.imageUpdatesSectionTitle(),
				icon: ImageDown,
				to: "/applications/$id/settings/image-polling",
			},
			{
				title: () => m.envTitle(),
				icon: Braces,
				to: "/applications/$id/settings/environment",
			},
			{
				title: () => m.rollbackSettingsTitle(),
				icon: RotateCcw,
				to: "/applications/$id/settings/rollback",
			},
		],
	},
];

function ApplicationsLayout() {
	const { id } = Route.useParams();
	const { data: application } = useFetch<Application>(`/applications/${id}`);
	const pathname = useRouterState({ select: (state) => state.location.pathname });

	return (
		<SidebarLayout
			sidebar={<ResourceSidebar groups={sidebarGroups} pathname={pathname} id={id} />}
			breadcrumb={
				<>
					<BreadcrumbItem>
						<BreadcrumbLink
							render={<Link to="/applications">{m.pageApplications()}</Link>}
						></BreadcrumbLink>
					</BreadcrumbItem>
					<BreadcrumbSeparator />
					{pathname.includes("/settings") ||
					pathname.includes("/history") ||
					pathname.includes("/health") ||
					pathname.includes("/monitoring") ? (
						<>
							<BreadcrumbItem>
								<BreadcrumbLink
									render={
										<Link to="/applications/$id/details" params={{ id }}>
											{application?.name}
										</Link>
									}
								></BreadcrumbLink>
							</BreadcrumbItem>
							<BreadcrumbSeparator />
							<BreadcrumbItem>
								<BreadcrumbPage>
									{pathname.includes("/history")
										? m.applicationHistory()
										: pathname.includes("/health")
											? m.healthTitle()
											: pathname.includes("/monitoring")
												? m.monitoringTitle()
												: m.settings()}
								</BreadcrumbPage>
							</BreadcrumbItem>
						</>
					) : (
						<BreadcrumbItem>
							<BreadcrumbPage>{application?.name}</BreadcrumbPage>
						</BreadcrumbItem>
					)}
				</>
			}
		>
			<ComposeWarningsBanner warnings={application?.warnings} />
			<Outlet />
		</SidebarLayout>
	);
}

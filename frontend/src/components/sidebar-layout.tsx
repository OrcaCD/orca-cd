import { Link, Outlet, useRouterState } from "@tanstack/react-router";
import type { LucideIcon } from "lucide-react";
import type { FileRoutesByTo } from "@/routeTree.gen";
import type { ReactNode } from "react";
import {
	Breadcrumb,
	BreadcrumbItem,
	BreadcrumbLink,
	BreadcrumbList,
	BreadcrumbPage,
	BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { Kbd, KbdGroup } from "@/components/ui/kbd";
import { Separator } from "@/components/ui/separator";
import {
	Sidebar,
	SidebarContent,
	SidebarGroup,
	SidebarGroupContent,
	SidebarGroupLabel,
	SidebarMenu,
	SidebarMenuButton,
	SidebarMenuItem,
	useSidebar,
	SidebarInset,
	SidebarProvider,
	SidebarTrigger,
} from "@/components/ui/sidebar";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { m } from "@/lib/paraglide/messages";
import { isApple } from "@/lib/utils";
import { resourcePaths } from "@/lib/navigation";
import { resourceLabels } from "@/lib/permission-labels";
import {
	type DetailedResourceKind,
	type ResourceErrorTexts,
	ResourceOutlet,
} from "@/components/resources/resource-outlet";

/** Section navigation uses the same quiet line marker as the primary navigation. */
const sidebarMenuButtonClass =
	"relative text-muted-foreground hover:bg-transparent hover:text-foreground active:bg-transparent data-active:bg-transparent data-active:text-foreground before:absolute before:inset-y-2 before:left-0 before:w-0.5 before:rounded-full before:bg-primary before:opacity-0 data-active:before:opacity-100";

type SidebarPage = {
	title: () => string;
	icon: LucideIcon;
};

export function isActivePath(pathname: string, path: string) {
	return pathname === path || pathname.startsWith(`${path}/`);
}

function PageGroup({ title, pages }: { title: string; pages: (SidebarPage & { path: string })[] }) {
	const { isMobile, setOpenMobile } = useSidebar();
	const pathname = usePathname();

	return (
		<SidebarGroup>
			<SidebarGroupLabel>{title}</SidebarGroupLabel>
			<SidebarGroupContent>
				<SidebarMenu>
					{pages.map((page) => (
						<SidebarMenuItem key={page.path} className="mb-0.5">
							<SidebarMenuButton
								isActive={isActivePath(pathname, page.path)}
								className={sidebarMenuButtonClass}
								render={
									<Link to={page.path} onClick={() => isMobile && setOpenMobile(false)}>
										<page.icon />
										<span>{page.title()}</span>
									</Link>
								}
							/>
						</SidebarMenuItem>
					))}
				</SidebarMenu>
			</SidebarGroupContent>
		</SidebarGroup>
	);
}

function usePathname() {
	return useRouterState({ select: (state) => state.location.pathname });
}

export type SectionPage = SidebarPage & { to: keyof FileRoutesByTo };

/** Layout of a section with a flat list of pages, like the user settings. */
export function SectionLayout({
	title,
	sidebarTitle = title,
	pages,
}: {
	title: string;
	sidebarTitle?: string;
	pages: SectionPage[];
}) {
	const pathname = usePathname();

	return (
		<SidebarLayout
			sidebar={
				<PageGroup title={sidebarTitle} pages={pages.map((page) => ({ ...page, path: page.to }))} />
			}
			breadcrumb={
				<>
					<BreadcrumbItem>
						<BreadcrumbPage>{title}</BreadcrumbPage>
					</BreadcrumbItem>
					<BreadcrumbSeparator />
					<BreadcrumbItem>
						<BreadcrumbPage>{pages.find((page) => page.to === pathname)?.title()}</BreadcrumbPage>
					</BreadcrumbItem>
				</>
			}
		>
			<Outlet />
		</SidebarLayout>
	);
}

export type ResourcePageGroup = {
	title: () => string;
	/** Names all pages of the group in the breadcrumb, instead of their own titles. */
	breadcrumbTitle?: () => string;
	pages: (SidebarPage & {
		to: Extract<keyof FileRoutesByTo, `/${string}/$id/${string}`>;
	})[];
};

/** Layout of the pages about a single resource, which start at its details. */
export function ResourceDetailLayout({
	kind,
	id,
	resource,
	error,
	errorTexts,
	groups,
	banner,
}: {
	kind: DetailedResourceKind;
	id: string;
	/** Undefined while it is loading and when that failed. */
	resource: { name: string } | undefined;
	error: unknown;
	errorTexts: ResourceErrorTexts;
	groups: ResourcePageGroup[];
	/** Shown above all pages. */
	banner?: ReactNode;
}) {
	const pathname = usePathname();
	const name = resource?.name ?? id;
	const listPath = resourcePaths[kind];
	const detailsPath = `${listPath}/$id/details` as const;
	const sidebarGroups = groups.map((group) => ({
		...group,
		pages: group.pages.map((page) => ({ ...page, path: page.to.replace("$id", id) })),
	}));
	const current = sidebarGroups
		.flatMap((group) =>
			group.pages.map((page) => ({ ...page, title: group.breadcrumbTitle ?? page.title })),
		)
		.find((page) => isActivePath(pathname, page.path));
	const onSubPage = current !== undefined && current.to !== detailsPath;

	return (
		<SidebarLayout
			sidebar={sidebarGroups.map((group) => (
				<PageGroup key={group.title()} title={group.title()} pages={group.pages} />
			))}
			breadcrumb={
				<>
					<BreadcrumbItem>
						<BreadcrumbLink render={<Link to={listPath}>{resourceLabels[kind]()}</Link>} />
					</BreadcrumbItem>
					<BreadcrumbSeparator />
					<BreadcrumbItem>
						{onSubPage ? (
							<BreadcrumbLink
								render={
									<Link to={detailsPath} params={{ id }}>
										{name}
									</Link>
								}
							/>
						) : (
							<BreadcrumbPage>{name}</BreadcrumbPage>
						)}
					</BreadcrumbItem>
					{onSubPage && (
						<>
							<BreadcrumbSeparator />
							<BreadcrumbItem>
								<BreadcrumbPage>{current.title()}</BreadcrumbPage>
							</BreadcrumbItem>
						</>
					)}
				</>
			}
		>
			{banner}
			<ResourceOutlet kind={kind} resource={resource} error={error} texts={errorTexts} />
		</SidebarLayout>
	);
}

type ResourcePage = SidebarPage & {
	to: Extract<keyof FileRoutesByTo, `/${string}/$id/${string}`>;
};

export type ResourceGroup = {
	title: () => string;
	children: ResourcePage[];
};

/** For the detail pages that do not use `ResourceDetailLayout` yet. */
export function ResourceSidebar({ groups, id }: { groups: ResourceGroup[]; id: string }) {
	return groups.map((group) => (
		<PageGroup
			key={group.title()}
			title={group.title()}
			pages={group.children.map((page) => ({ ...page, path: page.to.replace("$id", id) }))}
		/>
	));
}

interface SidebarLayoutProps {
	sidebar: ReactNode;
	breadcrumb: ReactNode;
	children: ReactNode;
}

/** The sidebar is fixed below the sticky app header, whose height is provided by AppHeader. */
export function SidebarLayout({ sidebar, breadcrumb, children }: SidebarLayoutProps) {
	return (
		<SidebarProvider className="min-h-[calc(100svh-var(--app-header-height))]">
			<Sidebar collapsible="icon" className="border-r md:top-(--app-header-height) md:h-auto">
				<SidebarContent className="pt-2">{sidebar}</SidebarContent>
			</Sidebar>
			<SidebarInset className="min-w-0">
				<div className="mx-auto w-full max-w-screen-2xl space-y-6 overflow-y-auto px-4 py-5 sm:px-6 lg:px-8 lg:py-6">
					<div className="flex h-8 items-center gap-2">
						<Tooltip>
							<TooltipTrigger
								render={<SidebarTrigger className="-ml-1.5 text-muted-foreground" />}
							/>
							<TooltipContent>
								<p>{m.toggleSidebar()}</p>
								<KbdGroup>
									<Kbd>{isApple ? "⌘" : "Ctrl"}</Kbd>
									<Kbd>B</Kbd>
								</KbdGroup>
							</TooltipContent>
						</Tooltip>
						<Separator
							orientation="vertical"
							className="mr-1.5 my-auto data-[orientation=vertical]:h-4"
						/>
						<Breadcrumb className="min-w-0">
							<BreadcrumbList>{breadcrumb}</BreadcrumbList>
						</Breadcrumb>
					</div>
					{children}
				</div>
			</SidebarInset>
		</SidebarProvider>
	);
}

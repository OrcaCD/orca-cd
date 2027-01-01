import {
	useDeferredValue,
	useMemo,
	useRef,
	useState,
	type ComponentType,
	type ReactNode,
} from "react";
import type { ColumnDef, ColumnVisibilityState } from "@tanstack/react-table";
import { Plus } from "lucide-react";
import { EmptyState } from "@/components/empty-state";
import { PageContainer, PageHeader } from "@/components/page-header";
import { SearchField } from "@/components/search-field";
import { ResourceTable } from "@/components/tables/resource-table";
import type { dataTableFeatures } from "@/components/tables/table-features";
import { Button } from "@/components/ui/button";
import { useSharedDialog, type SharedDialogProps } from "@/hooks/use-shared-dialog";
import { useStoredChoice } from "@/hooks/use-stored-choice";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { toSearchableText } from "@/lib/utils";
import {
	ResourceGrid,
	ResourceGridSkeleton,
	ResourceTableSkeleton,
	type ResourceKind,
} from "./collection-states";
import { LayoutToggleGroup, resourceLayouts } from "./layout-toggle-group";
import ErrorAlert from "@/components/alerts/error-alert";
import { resourceIcons } from "@/lib/permission-labels";

interface ResourceListPageProps<T extends { id: string }> {
	kind: ResourceKind;
	/** The request that loads the resources. */
	list: { data: T[] | undefined; error?: unknown; isLoading: boolean };
	texts: {
		title: string;
		description: string;
		create: string;
		searchLabel: string;
		searchPlaceholder: string;
		loading: string;
		emptyTitle: string;
		emptyDescription: string;
		noMatchesTitle: string;
		noMatchesDescription: string;
		total: (count: number) => string;
	};
	createDialog: ComponentType<SharedDialogProps>;
	/** Text the search looks through, every value of the item by default. */
	searchText?: (item: T) => string;
	/** Filters next to the search. */
	filters?: {
		active: boolean;
		/** Has to be stable, otherwise the list is filtered again on every render. */
		matches: (item: T) => boolean;
		noMatchesDescription: string;
		clear: () => void;
		controls: ReactNode;
	};
	banner?: ReactNode;
	renderCard: (item: T) => ReactNode;
	columns: ColumnDef<typeof dataTableFeatures, T>[];
	initialVisibility: ColumnVisibilityState;
}

/** Page that lists all resources of a kind as cards or as a table, and offers to create one. */
export function ResourceListPage<T extends { id: string }>({
	kind,
	list: { data: items, error, isLoading },
	texts,
	createDialog: CreateDialog,
	searchText = toSearchableText,
	filters,
	banner,
	renderCard,
	columns,
	initialVisibility,
}: ResourceListPageProps<T>) {
	const [layout, setLayout] = useStoredChoice("orca-preferred-layout", resourceLayouts, "grid");
	const [search, setSearch] = useState("");
	const searchInputRef = useRef<HTMLInputElement>(null);
	const { mainTriggerProps, triggerProps, dialogProps } = useSharedDialog();
	const { can } = usePermissions();
	const canCreate = can(kind, "create");

	// The list filters behind the input, so typing stays responsive with many items.
	const query = useDeferredValue(search).trim().toLowerCase();
	const found = useMemo(
		() => (query ? items?.filter((item) => searchText(item).toLowerCase().includes(query)) : items),
		[items, query, searchText],
	);
	const matches = filters?.matches;
	const visible = useMemo(() => (matches ? found?.filter(matches) : found) ?? [], [found, matches]);

	const createLabel = (
		<>
			<Plus />
			{texts.create}
		</>
	);

	return (
		<PageContainer>
			<PageHeader
				title={texts.title}
				description={texts.description}
				actions={canCreate && <Button {...mainTriggerProps}>{createLabel}</Button>}
			/>
			{canCreate && <CreateDialog {...dialogProps} />}
			{banner}

			<div className="space-y-4">
				{(items?.length !== 0 || filters?.active || search.length > 0) && (
					<div className="flex flex-wrap items-center gap-2 sm:gap-3">
						<SearchField
							value={search}
							onChange={setSearch}
							inputRef={searchInputRef}
							label={texts.searchLabel}
							placeholder={texts.searchPlaceholder}
							className="min-w-0 flex-1"
						/>
						{filters && (
							<div className="order-last flex w-full gap-2 md:order-none md:w-auto">
								{filters.controls}
							</div>
						)}
						<LayoutToggleGroup layout={layout} setLayout={setLayout} />
					</div>
				)}

				{isLoading ? (
					layout === "grid" ? (
						<ResourceGridSkeleton kind={kind} label={texts.loading} />
					) : (
						<ResourceTableSkeleton label={texts.loading} />
					)
				) : !items ? (
					<ErrorAlert title={m.somethingWentWrong()} error={error} />
				) : items.length === 0 ? (
					<EmptyState
						icon={resourceIcons[kind]}
						title={texts.emptyTitle}
						description={texts.emptyDescription}
						action={canCreate && <Button {...triggerProps}>{createLabel}</Button>}
					/>
				) : visible.length === 0 ? (
					<EmptyState
						variant="noMatches"
						title={texts.noMatchesTitle}
						description={
							filters?.active ? filters.noMatchesDescription : texts.noMatchesDescription
						}
						action={
							<Button
								variant="outline"
								onClick={() => {
									setSearch("");
									filters?.clear();
									searchInputRef.current?.focus();
								}}
							>
								{filters?.active ? m.filtersClear() : m.searchClear()}
							</Button>
						}
					/>
				) : layout === "grid" ? (
					<ResourceGrid>{visible.map(renderCard)}</ResourceGrid>
				) : (
					<ResourceTable
						columns={columns}
						data={visible}
						initialVisibility={initialVisibility}
						total={texts.total(visible.length)}
					/>
				)}
			</div>
		</PageContainer>
	);
}

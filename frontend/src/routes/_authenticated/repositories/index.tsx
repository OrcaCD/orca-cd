import { columns } from "@/components/repositories/repository-columns";
import { PageContainer, PageHeader } from "@/components/page-header";
import {
	EmptyState,
	ResourceGrid,
	ResourceGridSkeleton,
	ResourceTableSkeleton,
} from "@/components/resources/collection-states";
import { ResourceToolbar } from "@/components/resource-toolbar";
import { ResourceTable } from "@/components/tables/resource-table";
import CreateRepositoryDialog from "@/components/repositories/create-repository-dialog";
import { useSharedDialog } from "@/hooks/use-shared-dialog";
import type { Repository } from "@/lib/repositories";
import { createFileRoute } from "@tanstack/react-router";
import { useFetch } from "@/lib/api";
import type { ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import { useDeferredValue, useMemo, useRef, useState } from "react";
import { GitBranch, Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { RepositoryCard } from "@/components/repositories/repository-card";
import { groupBy, toSearchableText } from "@/lib/utils";
import { usePreferredLayout } from "@/lib/layout-preference";

export const Route = createFileRoute("/_authenticated/repositories/")({
	component: RepositoriesPage,
	head: () => ({
		meta: [
			{
				title: m.pageRepositories(),
			},
		],
	}),
});

function RepositoriesPage() {
	const { data, isLoading } = useFetch<Repository[]>("/repositories");
	const { data: applications } = useFetch<ApplicationListItem[]>("/applications");
	const applicationsByRepository = useMemo(
		() => (applications ? groupBy(applications, (app) => app.repositoryId) : undefined),
		[applications],
	);

	const [searchQuery, setSearchQuery] = useState("");
	const searchInputRef = useRef<HTMLInputElement>(null);
	// The empty state disappears as soon as the first repository exists, its webhook summary has to stay.
	const {
		fallbackRef: addRepositoryRef,
		triggerProps: addRepositoryTrigger,
		openFrom: openAddRepository,
		dialogProps: addRepositoryDialog,
	} = useSharedDialog();
	const { can } = usePermissions();
	const canCreate = can("repository", "create");
	const { preferredLayout: viewMode, setPreferredLayout: setViewMode } = usePreferredLayout();

	const deferredSearchQuery = useDeferredValue(searchQuery);
	const filteredRepositories = useMemo(() => {
		const query = deferredSearchQuery.trim().toLowerCase();

		if (!query) {
			return data ?? [];
		}

		return (
			data?.filter((repository) => {
				return toSearchableText(repository).includes(query);
			}) ?? []
		);
	}, [data, deferredSearchQuery]);

	return (
		<PageContainer>
			<PageHeader
				title={m.pageRepositories()}
				description={m.repositoriesPageDescription()}
				actions={
					canCreate && (
						<Button {...addRepositoryTrigger} ref={addRepositoryRef} onClick={openAddRepository}>
							<Plus />
							{m.addRepository()}
						</Button>
					)
				}
			/>
			{canCreate && <CreateRepositoryDialog {...addRepositoryDialog} />}

			<div className="space-y-4">
				{(data?.length !== 0 || searchQuery.length > 0) && (
					<ResourceToolbar
						viewMode={viewMode}
						setViewMode={setViewMode}
						value={searchQuery}
						onChange={setSearchQuery}
						inputRef={searchInputRef}
						label={m.searchRepositoriesLabel()}
						placeholder={m.searchRepositories()}
					/>
				)}

				{isLoading ? (
					viewMode === "grid" ? (
						<ResourceGridSkeleton kind="repository" label={m.loadingRepositories()} />
					) : (
						<ResourceTableSkeleton label={m.loadingRepositories()} />
					)
				) : data?.length === 0 ? (
					<EmptyState
						icon={GitBranch}
						title={m.noRepositoriesYet()}
						description={m.noRepositoriesYetDescription()}
						action={
							canCreate && (
								<Button {...addRepositoryTrigger} onClick={openAddRepository}>
									<Plus />
									{m.addRepository()}
								</Button>
							)
						}
					/>
				) : filteredRepositories.length === 0 ? (
					<EmptyState
						variant="noMatches"
						title={m.noRepositoriesFound()}
						description={m.noRepositoriesFoundDescription()}
						action={
							<Button
								variant="outline"
								onClick={() => {
									setSearchQuery("");
									searchInputRef.current?.focus();
								}}
							>
								{m.searchClear()}
							</Button>
						}
					/>
				) : viewMode === "grid" ? (
					<ResourceGrid>
						{filteredRepositories.map((repository) => (
							<RepositoryCard
								key={repository.id}
								repository={repository}
								apps={
									applicationsByRepository && (applicationsByRepository.get(repository.id) ?? [])
								}
							/>
						))}
					</ResourceGrid>
				) : (
					<ResourceTable
						columns={columns}
						data={filteredRepositories}
						initialVisibility={{ authMethod: false, createdAt: false }}
						total={m.cardScopeRepositories({ count: filteredRepositories.length })}
					/>
				)}
			</div>
		</PageContainer>
	);
}

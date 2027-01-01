import { useMemo } from "react";
import { createFileRoute } from "@tanstack/react-router";
import CreateRepositoryDialog from "@/components/repositories/create-repository-dialog";
import { RepositoryCard } from "@/components/repositories/repository-card";
import { columns } from "@/components/repositories/repository-columns";
import { ResourceListPage } from "@/components/resources/resource-list-page";
import { useApplications } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { useRepositories } from "@/lib/repositories";
import { groupBy } from "@/lib/utils";

export const Route = createFileRoute("/_authenticated/repositories/")({
	component: RepositoriesPage,
	head: () => ({
		meta: [{ title: m.pageRepositories() }],
	}),
});

function RepositoriesPage() {
	const list = useRepositories();
	const { data: applications } = useApplications();
	const applicationsByRepository = useMemo(
		() => (applications ? groupBy(applications, (app) => app.repositoryId) : undefined),
		[applications],
	);

	return (
		<ResourceListPage
			kind="repository"
			list={list}
			texts={{
				title: m.pageRepositories(),
				description: m.repositoriesPageDescription(),
				create: m.addRepository(),
				searchLabel: m.searchRepositoriesLabel(),
				searchPlaceholder: m.searchRepositories(),
				loading: m.loadingRepositories(),
				emptyTitle: m.noRepositoriesYet(),
				emptyDescription: m.noRepositoriesYetDescription(),
				noMatchesTitle: m.noRepositoriesFound(),
				noMatchesDescription: m.noRepositoriesFoundDescription(),
				total: (count) => m.cardScopeRepositories({ count }),
			}}
			createDialog={CreateRepositoryDialog}
			renderCard={(repository) => (
				<RepositoryCard
					key={repository.id}
					repository={repository}
					apps={applicationsByRepository && (applicationsByRepository.get(repository.id) ?? [])}
				/>
			)}
			columns={columns}
			initialVisibility={{ authMethod: false, createdAt: false }}
		/>
	);
}

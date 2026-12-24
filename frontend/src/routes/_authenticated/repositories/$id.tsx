import { createFileRoute } from "@tanstack/react-router";
import { FileKey, Info, KeyRound, RefreshCw } from "lucide-react";
import { ResourceDetailLayout, type ResourcePageGroup } from "@/components/sidebar-layout";
import { m } from "@/lib/paraglide/messages";
import { useRepository } from "@/lib/repositories";

export const Route = createFileRoute("/_authenticated/repositories/$id")({
	component: RepositoryLayout,
});

const pageGroups: ResourcePageGroup[] = [
	{
		title: () => m.management(),
		pages: [{ title: () => m.details(), icon: Info, to: "/repositories/$id/details" }],
	},
	{
		title: () => m.settings(),
		pages: [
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
	const { data: repository, error } = useRepository(id);

	return (
		<ResourceDetailLayout
			kind="repository"
			id={id}
			resource={repository}
			error={error}
			errorTexts={{
				notFound: m.repositoryNotFoundTitle(),
				notFoundDescription: m.repositoryNotFoundDescription(),
				back: m.repositoryBackToRepositories(),
				failed: m.repositoryDetailsLoadFailed(),
			}}
			groups={pageGroups}
		/>
	);
}

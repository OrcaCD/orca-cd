import z from "zod";
import type { AnyFieldApi } from "@tanstack/react-form";
import type { RepositoryFileSource } from "@/components/repositories/repository-file-browser";
import { additionalFileDestination, isComposeFile, maxAdditionalFiles } from "@/lib/compose-files";
import { m } from "@/lib/paraglide/messages";
import { useRepositoryBranches, useRepositoryTree } from "@/lib/repositories";

export const applicationSchema = z.object({
	name: z
		.string()
		.trim()
		.min(1, m.validationApplicationNameRequired())
		.max(128, m.validationApplicationNameMaxLength()),
	icon: z.string(),
	repositoryId: z.string().min(1, m.validationRepositoryRequired()),
	agentId: z.string().min(1, m.validationAgentRequired()),
	branch: z
		.string()
		.trim()
		.min(1, m.validationBranchRequired())
		.max(256, m.validationBranchMaxLength()),
	path: z
		.string()
		.trim()
		.min(1, m.validationPathRequired())
		.max(512, m.validationPathMaxLength())
		.refine(isComposeFile, {
			message: m.validationPathMustBeYAML(),
		}),
	additionalFilePaths: z.array(z.string()).max(maxAdditionalFiles),
	deleteOldImages: z.boolean(),
	composeSettingsEnabled: z.boolean(),
});

export const minImagePollIntervalSeconds = 60;
export const defaultImagePollIntervalSeconds = 120;

export const imagePollingSchema = z.discriminatedUnion("imagePollEnabled", [
	z.object({
		imagePollEnabled: z.literal(true),
		imagePollIntervalSeconds: z
			.number()
			.int()
			.min(
				minImagePollIntervalSeconds,
				m.validationImagePollIntervalMin({ min: minImagePollIntervalSeconds }),
			),
	}),
	// The interval is hidden, so it must not keep the form from being saved.
	z.object({ imagePollEnabled: z.literal(false), imagePollIntervalSeconds: z.number() }),
]);

/** Listeners of the source fields, which clear what was chosen from the previous source. */
export const sourceListeners = {
	repositoryId: ({ fieldApi }: { fieldApi: AnyFieldApi }) =>
		fieldApi.form.setFieldValue("branch", ""),
	branch: ({ fieldApi }: { fieldApi: AnyFieldApi }) => fieldApi.form.setFieldValue("path", ""),
	// Files outside of the directory of the compose file can't be deployed with it.
	path: ({ value: composePath, fieldApi }: { value: string; fieldApi: AnyFieldApi }) =>
		fieldApi.form.setFieldValue("additionalFilePaths", (files: string[]) =>
			files.filter((file) => additionalFileDestination(composePath, file) !== null),
		),
};

/** Loads the branches of a repository and the files of one of them, as far as the user may see them. */
export function useRepositorySource({
	repositoryId,
	branch,
	canListBranches = true,
	canBrowseFiles = true,
}: {
	repositoryId: string;
	branch: string;
	canListBranches?: boolean;
	canBrowseFiles?: boolean;
}) {
	const { data: branches, isLoading: isBranchesLoading } = useRepositoryBranches(
		canListBranches ? repositoryId : "",
	);
	const {
		data: entries,
		isLoading,
		error,
	} = useRepositoryTree(canBrowseFiles ? repositoryId : "", branch);

	const fileSource: RepositoryFileSource = {
		repositoryId,
		branch,
		entries,
		isLoading,
		loadFailed: Boolean(error && !entries),
	};
	return { branches, isBranchesLoading, fileSource };
}

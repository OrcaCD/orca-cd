import { useId, useMemo } from "react";
import { m } from "@/lib/paraglide/messages";
import { Field, FieldDescription, FieldLabel } from "@/components/ui/field";
import {
	RepositoryFileBrowser,
	RepositoryFileSelection,
	type RepositoryFileSource,
} from "@/components/repositories/repository-file-browser";

export const maxAdditionalFiles = 64;

const reserved = new Set([
	"compose.yaml",
	"compose.override.yaml",
	"compose.override.yml",
	"docker-compose.override.yaml",
	"docker-compose.override.yml",
	".env",
]);

export function additionalFileDestination(composePath: string, repositoryPath: string) {
	if (!composePath || repositoryPath === composePath || repositoryPath.trim() !== repositoryPath) {
		return null;
	}
	const prefix = composePath.slice(0, composePath.lastIndexOf("/") + 1);
	if (!repositoryPath.startsWith(prefix)) {
		return null;
	}
	const destination = repositoryPath.slice(prefix.length);
	const segments = destination.split("/");
	if (
		reserved.has(segments[0].toLowerCase()) ||
		segments.some((segment) => !segment || segment === "." || segment === "..") ||
		destination.includes("\\") ||
		destination.includes(":")
	) {
		return null;
	}
	return destination;
}

export function AdditionalFilesField({
	composePath,
	source,
	value,
	onChange,
	readOnly = false,
}: {
	composePath: string;
	source: RepositoryFileSource;
	value: string[];
	onChange: (paths: string[]) => void;
	readOnly?: boolean;
}) {
	const labelId = useId();
	const descriptionId = useId();
	const files = useMemo(
		() =>
			(source.entries ?? []).flatMap(({ type, path }) => {
				const destination = type === "file" ? additionalFileDestination(composePath, path) : null;
				return destination === null ? [] : [{ path, displayPath: destination }];
			}),
		[composePath, source.entries],
	);
	if ((!composePath || readOnly) && value.length === 0) {
		return null;
	}

	const directory = composePath.slice(0, composePath.lastIndexOf("/") + 1);
	function removeFile(path: string) {
		onChange(value.filter((selected) => selected !== path));
	}

	return (
		<Field>
			<FieldLabel id={labelId}>{m.additionalFiles()}</FieldLabel>
			<FieldDescription id={descriptionId}>{m.additionalFilesDescription()}</FieldDescription>
			<div
				role="group"
				aria-labelledby={labelId}
				aria-describedby={descriptionId}
				className="flex min-w-0 flex-col gap-2"
			>
				<RepositoryFileSelection
					files={value.map((path) => {
						const destination = additionalFileDestination(composePath, path);
						return { path, displayPath: destination === null ? path : "./" + destination };
					})}
					onRemove={readOnly ? undefined : removeFile}
				/>
				{!readOnly && composePath && (
					<RepositoryFileBrowser
						key={JSON.stringify([source.repositoryId, source.branch, directory])}
						files={files}
						selectedPaths={value}
						onSelect={(path) =>
							value.includes(path) ? removeFile(path) : onChange([...value, path].sort())
						}
						browseLabel={m.browseAdditionalFiles()}
						searchLabel={m.searchAdditionalFiles()}
						emptyMessage={m.noAdditionalFilesAvailable()}
						isLoading={source.isLoading}
						loadFailed={source.loadFailed}
						selectionLimit={maxAdditionalFiles}
					/>
				)}
			</div>
		</Field>
	);
}

import { useId, useMemo, type ComponentProps } from "react";
import { m } from "@/lib/paraglide/messages";
import { Field, FieldError, FieldLabel } from "@/components/ui/field";
import {
	RepositoryFileBrowser,
	RepositoryFileSelection,
	type RepositoryFileSource,
} from "@/components/repositories/repository-file-browser";

export function isComposeFile(path: string) {
	return path.endsWith(".yml") || path.endsWith(".yaml");
}

export function ComposeFileField({
	source,
	value,
	onChange,
	readOnly = false,
	invalid,
	errors,
}: {
	source: RepositoryFileSource;
	value: string;
	onChange: (path: string) => void;
	readOnly?: boolean;
	invalid?: boolean;
	errors?: ComponentProps<typeof FieldError>["errors"];
}) {
	const labelId = useId();
	const files = useMemo(() => {
		const paths = new Set<string>();
		for (const entry of source.entries ?? []) {
			const path = entry.path.trim().replace(/^\/+/, "");
			if (entry.type === "file" && isComposeFile(path)) {
				paths.add(path);
			}
		}
		return [...paths].map((path) => ({ path, displayPath: path }));
	}, [source.entries]);
	const unavailable = readOnly
		? value
			? undefined
			: m.noComposeFileSelected()
		: !source.repositoryId
			? m.selectRepositoryFirst()
			: !source.branch
				? m.selectBranchFirst()
				: undefined;

	return (
		<Field data-invalid={invalid}>
			<FieldLabel id={labelId}>{m.composeFile()}</FieldLabel>
			<div
				role="group"
				aria-labelledby={labelId}
				aria-invalid={invalid}
				className="flex min-w-0 flex-col gap-2"
			>
				<RepositoryFileSelection files={value ? [{ path: value, displayPath: value }] : []} />
				{unavailable && (
					<p className="rounded-md border px-3 py-2 text-sm text-muted-foreground">{unavailable}</p>
				)}
				{!readOnly && !unavailable && (
					<RepositoryFileBrowser
						key={JSON.stringify([source.repositoryId, source.branch])}
						files={files}
						selectedPaths={value ? [value] : []}
						onSelect={onChange}
						browseLabel={m.browseComposeFiles()}
						searchLabel={m.searchComposeFiles()}
						emptyMessage={m.noComposeFilesFoundInBranch()}
						isLoading={source.isLoading}
						loadFailed={source.loadFailed}
						startOpen={!value}
						initialFolder={value.slice(0, Math.max(0, value.lastIndexOf("/")))}
						closeOnSelect
						invalid={invalid}
					/>
				)}
			</div>
			{invalid && <FieldError errors={errors} />}
		</Field>
	);
}

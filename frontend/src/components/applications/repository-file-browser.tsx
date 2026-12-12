import { useMemo, useRef, useState } from "react";
import { ArrowUp, Check, ChevronDown, FileText, Folder, Search, X } from "lucide-react";
import { m } from "@/lib/paraglide/messages";
import { Button } from "@/components/ui/button";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible";
import { Input } from "@/components/ui/input";

export interface RepositoryTreeEntry {
	path: string;
	type: "file" | "dir";
}

export interface RepositoryFileSource {
	repositoryId: string;
	branch: string;
	entries: RepositoryTreeEntry[] | undefined;
	isLoading: boolean;
	loadFailed: boolean;
}

export interface RepositoryFile {
	path: string;
	displayPath: string;
}

export function RepositoryFileSelection({
	files,
	onRemove,
}: {
	files: RepositoryFile[];
	onRemove?: (path: string) => void;
}) {
	if (files.length === 0) {
		return null;
	}

	return (
		<ul className="divide-y overflow-hidden rounded-md border">
			{files.map(({ path, displayPath }) => (
				<li key={path} className="flex min-w-0 items-center gap-2 px-3 py-1.5">
					<FileText aria-hidden="true" className="size-4 shrink-0 text-muted-foreground" />
					<code className="min-w-0 flex-1 truncate text-xs" title={path}>
						{displayPath}
					</code>
					{onRemove && (
						<Button
							type="button"
							variant="ghost"
							size="icon-sm"
							aria-label={m.removeAdditionalFile({ path })}
							onClick={() => onRemove(path)}
						>
							<X aria-hidden="true" />
						</Button>
					)}
				</li>
			))}
		</ul>
	);
}

interface RepositoryFileBrowserProps {
	files: RepositoryFile[];
	selectedPaths: readonly string[];
	onSelect: (path: string) => void;
	browseLabel: string;
	searchLabel: string;
	emptyMessage: string;
	isLoading: boolean;
	loadFailed: boolean;
	startOpen?: boolean;
	initialFolder?: string;
	closeOnSelect?: boolean;
	selectionLimit?: number;
	invalid?: boolean;
}

export function RepositoryFileBrowser({
	files,
	selectedPaths,
	onSelect,
	browseLabel,
	searchLabel,
	emptyMessage,
	isLoading,
	loadFailed,
	startOpen = false,
	initialFolder = "",
	closeOnSelect = false,
	selectionLimit,
	invalid,
}: RepositoryFileBrowserProps) {
	const [open, setOpen] = useState(startOpen);
	const [folder, setFolder] = useState(initialFolder);
	const [query, setQuery] = useState("");
	const trigger = useRef<HTMLButtonElement>(null);
	const fileList = useRef<HTMLDivElement>(null);

	const sortedFiles = useMemo(
		() => [...files].sort((a, b) => a.displayPath.localeCompare(b.displayPath)),
		[files],
	);
	const search = query.trim().toLowerCase();
	// A refreshed tree can lose the current folder.
	const currentFolder =
		folder && sortedFiles.some(({ displayPath }) => displayPath.startsWith(folder + "/"))
			? folder
			: "";
	const prefix = currentFolder ? currentFolder + "/" : "";
	const folders = new Set<string>();
	const visibleFiles = sortedFiles.filter(({ displayPath }) => {
		if (search) {
			return displayPath.toLowerCase().includes(search);
		}
		if (!displayPath.startsWith(prefix)) {
			return false;
		}
		const relative = displayPath.slice(prefix.length);
		const slash = relative.indexOf("/");
		if (slash === -1) {
			return true;
		}
		folders.add(relative.slice(0, slash));
		return false;
	});

	const statusMessage = isLoading
		? m.loadingRepositoryTreeDots()
		: loadFailed
			? m.failedToLoadRepositoryFiles()
			: files.length === 0
				? emptyMessage
				: undefined;
	const selected = new Set(selectedPaths);
	const limitReached = selectionLimit !== undefined && selectedPaths.length >= selectionLimit;

	function changeFolder(nextFolder: string) {
		setFolder(nextFolder);
		if (fileList.current) {
			fileList.current.scrollTop = 0;
			fileList.current.focus({ preventScroll: true });
		}
	}

	return (
		<Collapsible
			open={open}
			onOpenChange={(nextOpen) => {
				if (nextOpen && closeOnSelect) {
					setFolder(initialFolder);
					setQuery("");
				}
				setOpen(nextOpen);
			}}
		>
			<CollapsibleTrigger
				aria-label={browseLabel}
				aria-invalid={invalid}
				render={
					<Button
						ref={trigger}
						type="button"
						variant="outline"
						className="group w-full justify-between"
					/>
				}
			>
				{m.browseRepositoryFiles()}
				<ChevronDown
					aria-hidden="true"
					className="transition-transform group-data-panel-open:rotate-180"
				/>
			</CollapsibleTrigger>
			<CollapsibleContent className="mt-2 overflow-hidden rounded-md border">
				{statusMessage ? (
					<p role="status" className="px-3 py-2 text-sm text-muted-foreground">
						{statusMessage}
					</p>
				) : (
					<>
						<div className="relative p-2">
							<Search
								aria-hidden="true"
								className="pointer-events-none absolute top-1/2 left-4 size-4 -translate-y-1/2 text-muted-foreground"
							/>
							<Input
								type="search"
								aria-label={searchLabel}
								placeholder={m.searchRepositoryFiles()}
								value={query}
								onChange={(event) => {
									setQuery(event.currentTarget.value);
									if (fileList.current) {
										fileList.current.scrollTop = 0;
									}
								}}
								onKeyDown={(event) => {
									if (event.key === "Enter") {
										event.preventDefault();
									}
								}}
								className="pl-8"
							/>
						</div>
						{!search && (
							<div className="flex min-w-0 items-center gap-2 border-b px-2 pb-2">
								{currentFolder && (
									<Button
										type="button"
										variant="ghost"
										size="icon-sm"
										aria-label={m.repositoryFileParentFolder()}
										onClick={() =>
											changeFolder(
												currentFolder.slice(0, Math.max(0, currentFolder.lastIndexOf("/"))),
											)
										}
									>
										<ArrowUp aria-hidden="true" />
									</Button>
								)}
								<span
									className="truncate px-2 font-mono text-xs text-muted-foreground"
									title={"./" + currentFolder}
									aria-live="polite"
								>
									./{currentFolder}
								</span>
							</div>
						)}
						<div
							ref={fileList}
							tabIndex={-1}
							className="max-h-48 overflow-y-auto p-1 focus-visible:ring-2 focus-visible:ring-ring/50 focus-visible:ring-inset"
						>
							{[...folders]
								.sort((a, b) => a.localeCompare(b))
								.map((name) => (
									<Button
										key={name}
										type="button"
										variant="ghost"
										size="sm"
										className="w-full justify-start"
										onClick={() => changeFolder(prefix + name)}
									>
										<Folder aria-hidden="true" />
										<span className="truncate">{name}</span>
									</Button>
								))}
							{visibleFiles.map(({ path, displayPath }) => {
								const isSelected = selected.has(path);
								return (
									<Button
										key={path}
										type="button"
										variant="ghost"
										size="sm"
										className="w-full justify-start aria-pressed:bg-accent"
										title={displayPath}
										aria-pressed={isSelected}
										disabled={!isSelected && limitReached}
										onClick={() => {
											onSelect(path);
											if (closeOnSelect) {
												setOpen(false);
												trigger.current?.focus({ preventScroll: true });
											}
										}}
									>
										<FileText aria-hidden="true" />
										<span className="min-w-0 flex-1 truncate text-left">
											{search ? displayPath : displayPath.slice(prefix.length)}
										</span>
										{isSelected && <Check aria-hidden="true" />}
									</Button>
								);
							})}
							{folders.size === 0 && visibleFiles.length === 0 && (
								<p role="status" className="px-2 py-3 text-sm text-muted-foreground">
									{m.noResults()}
								</p>
							)}
						</div>
					</>
				)}
			</CollapsibleContent>
		</Collapsible>
	);
}

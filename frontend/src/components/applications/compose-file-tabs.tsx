import { FileCode, Space, WrapText } from "lucide-react";
import { useMemo, useState } from "react";
import {
	buildComposeDiff,
	ComposeDiffLines,
	type ComposeDiff,
} from "@/components/applications/compose-diff-lines";
import { Button } from "@/components/ui/button";
import {
	CodeBlock,
	CodeBlockActions,
	CodeBlockContent,
	CodeBlockCopyButton,
	CodeBlockHeader,
	CodeBlockLine,
	CodeBlockTitle,
} from "@/components/ui/code-block";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useHighlightedCode } from "@/hooks/use-highlighted-code";
import type { Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";

export function ComposeFileTabs({ application }: { application: Application }) {
	const { composeFile, previousComposeFile = "" } = application;
	const composeLines = useHighlightedCode(composeFile, "yaml");
	// The lines of large compose files are not rendered again when only the page state changes.
	const manifestLines = useMemo(
		() => composeLines.map((line, index) => <CodeBlockLine key={index}>{line}</CodeBlockLine>),
		[composeLines],
	);
	const composeDiff = useMemo(
		() => buildComposeDiff(previousComposeFile, composeFile),
		[previousComposeFile, composeFile],
	);

	return (
		<Tabs defaultValue="manifest" className="space-y-4">
			<TabsList className="bg-muted">
				<TabsTrigger value="manifest">{m.manifest()}</TabsTrigger>
				<TabsTrigger value="diff">
					Diff
					{(composeDiff.additions > 0 || composeDiff.deletions > 0) && (
						<span className="font-mono text-xs">
							<span className="text-green-600 dark:text-green-400">+{composeDiff.additions}</span>{" "}
							<span className="text-red-600 dark:text-red-400">-{composeDiff.deletions}</span>
						</span>
					)}
				</TabsTrigger>
			</TabsList>

			<TabsContent value="manifest" className="space-y-4">
				<ComposeFileView path={application.path} copyValue={composeFile}>
					{manifestLines}
				</ComposeFileView>
			</TabsContent>

			<TabsContent value="diff" className="space-y-4">
				<ComposeDiffView
					path={application.path}
					previousComposeFile={previousComposeFile}
					composeLines={composeLines}
					diff={composeDiff}
				/>
			</TabsContent>
		</Tabs>
	);
}

// Its own component, so the previous compose file is only highlighted while the diff tab is open.
function ComposeDiffView({
	path,
	previousComposeFile,
	composeLines,
	diff,
}: {
	path: string;
	previousComposeFile: string;
	composeLines: React.ReactNode[];
	diff: ComposeDiff;
}) {
	const previousComposeLines = useHighlightedCode(previousComposeFile, "yaml");

	return (
		<ComposeFileView path={path}>
			<ComposeDiffLines
				diff={diff}
				previousLines={previousComposeLines}
				currentLines={composeLines}
			/>
		</ComposeFileView>
	);
}

function ComposeFileView({
	path,
	copyValue,
	children,
}: {
	path: string;
	copyValue?: string;
	children: React.ReactNode;
}) {
	const [wrap, setWrap] = useState(false);
	const [showWhitespace, setShowWhitespace] = useState(false);

	return (
		<CodeBlock data-show-whitespace={showWhitespace || undefined}>
			<CodeBlockHeader>
				<CodeBlockTitle>
					<FileCode />
					{path}
				</CodeBlockTitle>
				<CodeBlockActions>
					<Button
						variant="ghost"
						size="icon-xs"
						aria-label={m.showWhitespace()}
						aria-pressed={showWhitespace}
						className="aria-pressed:bg-muted aria-pressed:text-foreground"
						onClick={() => setShowWhitespace(!showWhitespace)}
					>
						<Space />
					</Button>
					<Button
						variant="ghost"
						size="icon-xs"
						aria-label={m.wrapLines()}
						aria-pressed={wrap}
						className="aria-pressed:bg-muted aria-pressed:text-foreground"
						onClick={() => setWrap(!wrap)}
					>
						<WrapText />
					</Button>
					{copyValue && <CodeBlockCopyButton value={copyValue} />}
				</CodeBlockActions>
			</CodeBlockHeader>
			<CodeBlockContent lineNumbers wrap={wrap}>
				{children}
			</CodeBlockContent>
		</CodeBlock>
	);
}

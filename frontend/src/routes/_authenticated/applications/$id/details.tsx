import { RelativeTime } from "@/components/relative-time";
import { AgentStatus } from "@/lib/agents";
import {
	deployApplication,
	getCatchUpState,
	HealthStatus,
	pullApplicationImages,
	SyncStatus,
	type Application,
} from "@/lib/applications";
import { createFileRoute } from "@tanstack/react-router";
import {
	ChevronDown,
	Clock,
	ExternalLink,
	FileCode,
	FolderGit2,
	GitBranch,
	GitCommit,
	GitPullRequestArrow,
	ImageDown,
	MousePointerClick,
	RefreshCw,
	Rocket,
	Server,
	Space,
	Sparkles,
	Webhook,
	Workflow,
	WrapText,
} from "lucide-react";
import { ApplicationStatusBadge } from "@/components/applications/application-status-badge";
import { RolledBackBanner } from "@/components/applications/rolled-back-banner";
import { ServiceActionsButton } from "@/components/applications/service-actions-button";
import { Button } from "@/components/ui/button";
import { ButtonGroup } from "@/components/ui/button-group";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";

import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useMemo, useState } from "react";
import { Card, CardAction, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import CopyButton from "@/components/copy-btn";
import { cn } from "@/lib/utils";
import { useFetch } from "@/lib/api";
import { toast } from "@/components/ui/toast";
import { m } from "@/lib/paraglide/messages";
import { useCanOnApplicationsOf, usePermissions } from "@/lib/permissions";
import {
	buildComposeDiff,
	ComposeDiffLines,
	type ComposeDiff,
} from "@/components/applications/compose-diff-lines";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import ErrorAlert from "@/components/alerts/error-alert";
import { getSyncTypeIcon, getSyncTypeLabel } from "@/components/repositories/repository-sync-type";
import { ApplicationEventSource } from "@/lib/application-events";
import { syncRepository, type Repository } from "@/lib/repositories";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import {
	CodeBlock,
	CodeBlockActions,
	CodeBlockContent,
	CodeBlockCopyButton,
	CodeBlockHeader,
	CodeBlockLine,
	CodeBlockTitle,
} from "@/components/ui/code-block";
import { useHighlightedCode } from "@/hooks/use-highlighted-code";

export const Route = createFileRoute("/_authenticated/applications/$id/details")({
	component: ApplicationDetailsPage,
	head: () => ({
		meta: [
			{
				title: `${m.pageApplications()} - ${m.details()}`,
			},
		],
	}),
});

function InfoCard({
	icon,
	label,
	action,
	loading,
	children,
}: {
	icon: React.ReactNode;
	label: string;
	action?: React.ReactNode;
	loading?: boolean;
	children: React.ReactNode;
}) {
	return (
		<Card className="gap-3 bg-card ring-0">
			<CardHeader className="min-h-7 items-center">
				<CardTitle className="flex items-center gap-2 text-sm font-normal text-muted-foreground">
					{icon}
					{label}
				</CardTitle>
				{action && !loading ? <CardAction className="row-span-1 -my-1">{action}</CardAction> : null}
			</CardHeader>
			<CardContent className="min-w-0 space-y-2">
				{loading ? (
					<>
						<Skeleton className="h-6 w-3/4" />
						<Skeleton className="h-4 w-1/2" />
						<Skeleton className="h-4 w-2/3" />
					</>
				) : (
					children
				)}
			</CardContent>
		</Card>
	);
}

function InfoValue({ className, ...props }: React.ComponentProps<"div">) {
	return <div className={cn("truncate text-base font-semibold", className)} {...props} />;
}

function InfoMeta({
	icon,
	title,
	children,
}: {
	icon: React.ReactNode;
	title?: string;
	children: React.ReactNode;
}) {
	return (
		<div className="flex min-w-0 items-start gap-2 text-sm text-muted-foreground" title={title}>
			<span className="flex h-5 shrink-0 items-center [&_svg]:size-3.5">{icon}</span>
			{/* Narrow tiles wrap onto a second line rather than cutting off the sentence. */}
			<span className="line-clamp-2 min-w-0 text-pretty wrap-break-word">{children}</span>
		</div>
	);
}

// Rollbacks are not syncs, so their sources are never the last sync source.
const lastSyncSourceIcons: Partial<Record<ApplicationEventSource, React.ReactNode>> = {
	[ApplicationEventSource.Manual]: <MousePointerClick />,
	[ApplicationEventSource.ApplicationCreated]: <Sparkles />,
	[ApplicationEventSource.RepositoryPolling]: <RefreshCw />,
	[ApplicationEventSource.RepositoryWebhook]: <Webhook />,
	[ApplicationEventSource.GitHubActions]: <Workflow />,
	[ApplicationEventSource.ImagePolling]: <RefreshCw />,
	[ApplicationEventSource.ImageWebhook]: <Webhook />,
	[ApplicationEventSource.AgentReconnect]: <RefreshCw />,
};

function ComposeFileView({
	path,
	copyValue,
	children,
}: {
	path?: string;
	copyValue?: string;
	children: React.ReactNode;
}) {
	const [wrap, setWrap] = useState(false);
	const [showWhitespace, setShowWhitespace] = useState(false);

	return (
		<CodeBlock data-show-whitespace={showWhitespace || undefined}>
			<CodeBlockHeader>
				{path && (
					<CodeBlockTitle>
						<FileCode />
						{path}
					</CodeBlockTitle>
				)}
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

const lastSyncSourceLabels: Partial<Record<ApplicationEventSource, () => string>> = {
	[ApplicationEventSource.Manual]: () => m.applicationInfoLastSyncSourceManual(),
	[ApplicationEventSource.ApplicationCreated]: () =>
		m.applicationInfoLastSyncSourceApplicationCreated(),
	[ApplicationEventSource.RepositoryPolling]: () =>
		m.applicationInfoLastSyncSourceRepositoryPolling(),
	[ApplicationEventSource.RepositoryWebhook]: () =>
		m.applicationInfoLastSyncSourceRepositoryWebhook(),
	[ApplicationEventSource.GitHubActions]: () => m.applicationInfoLastSyncSourceGitHubActions(),
	[ApplicationEventSource.ImagePolling]: () => m.applicationInfoLastSyncSourceImagePolling(),
	[ApplicationEventSource.ImageWebhook]: () => m.applicationInfoLastSyncSourceImageWebhook(),
	[ApplicationEventSource.AgentReconnect]: () => m.applicationInfoLastSyncSourceAgentReconnect(),
};

function getImageSyncTriggers(app?: Application): string | undefined {
	if (!app) {
		return undefined;
	}

	const imageTriggers: string[] = [];
	if (app.imagePollEnabled) {
		imageTriggers.push(
			m.applicationInfoSyncImagePolling({ seconds: app.imagePollIntervalSeconds }),
		);
	}
	if (app.imageWebhookEnabled) {
		imageTriggers.push(m.webhook());
	}
	if (imageTriggers.length === 0) {
		return undefined;
	}

	return m.applicationInfoSyncImages({ type: imageTriggers.join(", ") });
}

// Its own component, so the previous compose file is only highlighted while the diff tab is open.
function ComposeDiffView({
	path,
	previousComposeFile,
	composeLines,
	diff,
}: {
	path?: string;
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

function ApplicationDetailsPage() {
	const { id } = Route.useParams();

	const { data } = useFetch<Application>("/applications/" + id);
	const { can } = usePermissions();
	const canOnApplicationsOf = useCanOnApplicationsOf("repositoryId");
	const canDeploy = can("application", "deploy", id);
	const canPullImages = can("application", "pull_images", id);
	const maySyncRepository = !!data && can("repository", "sync", data.repositoryId);
	// Syncing redeploys every application of the repository
	const { data: repository } = useFetch<Repository>(
		maySyncRepository ? `/repositories/${data.repositoryId}` : null,
	);
	const canSyncRepository =
		maySyncRepository && canOnApplicationsOf(data.repositoryId, "deploy", repository?.appCount);

	const [deploying, setDeploying] = useState(false);

	const handleDeploy = async () => {
		setDeploying(true);
		try {
			await deployApplication(id);
			toast.add({ type: "success", title: m.deploymentStarted() });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedDeployApplication(),
			});
		} finally {
			setDeploying(false);
		}
	};

	const [syncingRepository, setSyncingRepository] = useState(false);

	const handleSyncRepository = async () => {
		if (!data) {
			return;
		}
		setSyncingRepository(true);
		try {
			await syncRepository(data.repositoryId);
			toast.add({ type: "success", title: m.syncTriggered() });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedTriggerSync(),
			});
		} finally {
			setSyncingRepository(false);
		}
	};

	const [pullingImages, setPullingImages] = useState(false);

	const handlePullImages = async () => {
		setPullingImages(true);
		try {
			await pullApplicationImages(id);
			toast.add({ type: "success", title: m.imagePullStarted() });
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedPullImages(),
			});
		} finally {
			setPullingImages(false);
		}
	};

	const imageSyncTriggers = getImageSyncTriggers(data);

	const deploymentInProgress =
		deploying || syncingRepository || pullingImages || data?.syncStatus === SyncStatus.Syncing;

	const composeFile = data?.composeFile ?? "";
	const previousComposeFile = data?.previousComposeFile ?? "";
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

	const rolledBack = Boolean(data?.rolledBackAt);
	const catchUpState = data ? getCatchUpState(data) : null;

	const catchUpBannerTitle =
		catchUpState === "waiting_for_reconnect" ? m.catchUpPendingTitle() : m.catchUpQueuedTitle();
	const catchUpBannerDescription = !data
		? ""
		: catchUpState === "waiting_for_reconnect"
			? data.commit
				? m.catchUpPendingDescription({
						commit: data.commit.slice(0, 7),
						agent: data.agentName,
					})
				: m.catchUpPendingDescriptionNoCommit({ agent: data.agentName })
			: data.agentStatus === AgentStatus.Error
				? data.commit
					? m.catchUpDockerErrorDescription({
							commit: data.commit.slice(0, 7),
							agent: data.agentName,
						})
					: m.catchUpDockerErrorDescriptionNoCommit({ agent: data.agentName })
				: data.commit
					? m.catchUpQueuedDescription({
							commit: data.commit.slice(0, 7),
							agent: data.agentName,
						})
					: m.catchUpQueuedDescriptionNoCommit({ agent: data.agentName });

	return (
		<div className="space-y-6">
			{data && rolledBack ? <RolledBackBanner application={data} /> : null}
			{data?.lastSyncError && !rolledBack && (
				<ErrorAlert title={m.syncFailed()} description={data.lastSyncError} />
			)}
			{data && catchUpState ? (
				<div
					role="status"
					className="flex items-start gap-3 rounded-xl border border-amber-500/40 bg-amber-500/5 p-4"
				>
					<Clock className="mt-0.5 size-4 shrink-0 text-amber-700 dark:text-amber-400" />
					<div className="min-w-0 space-y-1">
						<p className="font-semibold text-amber-700 dark:text-amber-400">{catchUpBannerTitle}</p>
						<p className="text-sm text-muted-foreground">{catchUpBannerDescription}</p>
					</div>
				</div>
			) : null}
			<div className="flex flex-col lg:flex-row lg:items-start justify-between gap-4">
				<div className="flex min-w-0 items-start gap-4">
					<div className="flex size-14 shrink-0 items-center justify-center rounded-xl bg-muted ring-1 ring-foreground/5 ring-inset">
						<StaticLucideIcon name={data?.icon} className="size-7 text-primary" />
					</div>
					<div className="min-w-0 space-y-1.5">
						<h1 className="text-2xl leading-8 font-semibold tracking-tight wrap-break-word">
							{data?.name}
						</h1>
						<div className="flex flex-wrap items-center gap-2">
							<ApplicationStatusBadge
								status={data?.syncStatus ?? SyncStatus.Unknown}
								catchUpState={catchUpState}
								type="sync"
							/>
							<ApplicationStatusBadge
								status={data?.healthStatus ?? HealthStatus.Unknown}
								type="health"
							/>
						</div>
					</div>
				</div>
				{canDeploy || canPullImages || canSyncRepository ? (
					<div className="flex flex-wrap items-center gap-2">
						{canDeploy && data && <ServiceActionsButton application={data} />}
						<ButtonGroup>
							{canDeploy && (
								<Tooltip>
									<TooltipTrigger
										render={
											<Button
												onClick={handleDeploy}
												disabled={deploymentInProgress}
												className={cn(
													"bg-clip-border",
													(canPullImages || canSyncRepository) && "border-r-primary-foreground/30",
												)}
											>
												<span className="mr-2 inline-flex overflow-hidden">
													<Rocket
														className={`h-4 w-4 ${deploymentInProgress ? "motion-safe:animate-rocket-launch" : ""}`}
													/>
												</span>
												{deploymentInProgress ? m.deploying() : m.deploy()}
											</Button>
										}
									/>
									<TooltipContent>{m.deployCurrentVersionDescription()}</TooltipContent>
								</Tooltip>
							)}
							{(canPullImages || canSyncRepository) && (
								<DropdownMenu>
									<DropdownMenuTrigger
										render={
											<Button
												size={canDeploy ? "icon" : "default"}
												aria-label={canDeploy ? m.deployOptions() : undefined}
												disabled={deploymentInProgress || !data}
												className="bg-clip-border"
											/>
										}
									>
										{!canDeploy && m.actions()}
										<ChevronDown className="h-4 w-4" />
									</DropdownMenuTrigger>
									<DropdownMenuContent align="end" className="w-72">
										{canSyncRepository && (
											<DropdownMenuItem
												onClick={handleSyncRepository}
												className="items-start cursor-pointer"
											>
												<GitPullRequestArrow className="mt-0.5 h-4 w-4" />
												<div className="flex flex-col gap-0.5">
													<span>{m.syncRepository()}</span>
													<span className="text-xs text-muted-foreground">
														{m.syncRepositoryDescription()}
													</span>
												</div>
											</DropdownMenuItem>
										)}
										{canPullImages && (
											<DropdownMenuItem
												onClick={handlePullImages}
												disabled={rolledBack}
												className="items-start cursor-pointer"
											>
												<ImageDown className="mt-0.5 h-4 w-4" />
												<div className="flex flex-col gap-0.5">
													<span>{m.pullImages()}</span>
													<span className="text-xs text-muted-foreground">
														{rolledBack ? m.pullImagesRolledBack() : m.pullImagesDescription()}
													</span>
												</div>
											</DropdownMenuItem>
										)}
									</DropdownMenuContent>
								</DropdownMenu>
							)}
						</ButtonGroup>
					</div>
				) : null}
			</div>

			<div className="grid grid-cols-1 gap-px overflow-hidden rounded-xl bg-border ring-1 ring-foreground/10 md:grid-cols-2 xl:grid-cols-[1.25fr_1fr_1fr_1fr] [&>div]:min-w-0 [&>div]:rounded-none">
				<InfoCard
					icon={<FolderGit2 className="h-4 w-4" />}
					label={m.applicationInfoRepository()}
					loading={!data}
					action={
						<Button
							variant="ghost"
							size="icon-sm"
							className="text-muted-foreground hover:text-foreground"
							aria-label={m.openRepository()}
							title={m.openRepository()}
							nativeButton={false}
							render={<a href={data?.repositoryUrl} target="_blank" rel="noopener noreferrer" />}
						>
							<ExternalLink />
						</Button>
					}
				>
					<InfoValue title={data?.repositoryName}>
						<a
							href={data?.repositoryUrl}
							target="_blank"
							rel="noopener noreferrer"
							className="hover:text-primary"
						>
							{data?.repositoryName}
						</a>
					</InfoValue>
					<InfoMeta icon={<GitBranch />} title={data?.branch}>
						<span className="font-mono">{data?.branch}</span>
					</InfoMeta>
				</InfoCard>
				<InfoCard
					icon={<GitCommit className="h-4 w-4" />}
					label={m.applicationInfoLatestCommit()}
					loading={!data}
					action={data?.commit ? <CopyButton text={data.commit} /> : null}
				>
					<InfoValue className="font-mono" title={data?.commit}>
						{data?.commit?.slice(0, 7) || "—"}
					</InfoValue>
					{data?.commitMessage ? (
						<p className="line-clamp-2 text-sm text-muted-foreground" title={data.commitMessage}>
							{data.commitMessage}
						</p>
					) : null}
				</InfoCard>
				<InfoCard
					icon={<Server className="h-4 w-4" />}
					label={m.applicationInfoTargetHost()}
					loading={!data}
				>
					<InfoValue title={data?.agentName}>{data?.agentName}</InfoValue>
				</InfoCard>
				<InfoCard
					icon={<Clock className="h-4 w-4" />}
					label={m.applicationInfoLastSync()}
					loading={!data}
				>
					{data?.lastSyncedAt ? (
						<InfoValue>
							<RelativeTime value={data.lastSyncedAt} />
						</InfoValue>
					) : (
						<InfoValue>{m.never()}</InfoValue>
					)}
					{data?.lastSyncSource ? (
						<InfoMeta icon={lastSyncSourceIcons[data.lastSyncSource]}>
							{lastSyncSourceLabels[data.lastSyncSource]?.()}
						</InfoMeta>
					) : null}
				</InfoCard>
			</div>

			<div className="flex flex-wrap items-center gap-x-6 gap-y-2 px-1">
				{data ? (
					<InfoMeta icon={getSyncTypeIcon(data.repositorySyncType, "")}>
						{m.applicationInfoRepositorySync({ type: getSyncTypeLabel(data.repositorySyncType) })}
					</InfoMeta>
				) : null}
				{imageSyncTriggers ? <InfoMeta icon={<ImageDown />}>{imageSyncTriggers}</InfoMeta> : null}
			</div>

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
					<ComposeFileView path={data?.path} copyValue={composeFile}>
						{manifestLines}
					</ComposeFileView>
				</TabsContent>

				<TabsContent value="diff" className="space-y-4">
					<ComposeDiffView
						path={data?.path}
						previousComposeFile={previousComposeFile}
						composeLines={composeLines}
						diff={composeDiff}
					/>
				</TabsContent>
			</Tabs>
		</div>
	);
}

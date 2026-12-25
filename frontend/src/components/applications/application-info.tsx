import {
	Clock,
	ExternalLink,
	FolderGit2,
	GitBranch,
	GitCommit,
	ImageDown,
	MousePointerClick,
	RefreshCw,
	Server,
	Sparkles,
	Webhook,
	Workflow,
	type LucideIcon,
} from "lucide-react";
import CopyButton from "@/components/copy-btn";
import { RelativeTime } from "@/components/relative-time";
import { SyncTypeIcon, syncTypeLabel } from "@/components/repositories/repository-sync-type";
import { Button } from "@/components/ui/button";
import { Card, CardAction, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { ApplicationEventSource } from "@/lib/application-events";
import type { Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { cn, shortCommit } from "@/lib/utils";

// Rollbacks are not syncs, so their sources are never the last sync source.
const lastSyncSources: Partial<
	Record<ApplicationEventSource, { icon: LucideIcon; label: () => string }>
> = {
	[ApplicationEventSource.Manual]: {
		icon: MousePointerClick,
		label: () => m.applicationInfoLastSyncSourceManual(),
	},
	[ApplicationEventSource.ApplicationCreated]: {
		icon: Sparkles,
		label: () => m.applicationInfoLastSyncSourceApplicationCreated(),
	},
	[ApplicationEventSource.RepositoryPolling]: {
		icon: RefreshCw,
		label: () => m.applicationInfoLastSyncSourceRepositoryPolling(),
	},
	[ApplicationEventSource.RepositoryWebhook]: {
		icon: Webhook,
		label: () => m.applicationInfoLastSyncSourceRepositoryWebhook(),
	},
	[ApplicationEventSource.GitHubActions]: {
		icon: Workflow,
		label: () => m.applicationInfoLastSyncSourceGitHubActions(),
	},
	[ApplicationEventSource.ImagePolling]: {
		icon: RefreshCw,
		label: () => m.applicationInfoLastSyncSourceImagePolling(),
	},
	[ApplicationEventSource.ImageWebhook]: {
		icon: Webhook,
		label: () => m.applicationInfoLastSyncSourceImageWebhook(),
	},
	[ApplicationEventSource.AgentReconnect]: {
		icon: RefreshCw,
		label: () => m.applicationInfoLastSyncSourceAgentReconnect(),
	},
};

function getImageSyncTriggers(app: Application): string | undefined {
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

/** What is deployed where, and how it is kept up to date. */
export function ApplicationInfo({ application }: { application: Application }) {
	const imageSyncTriggers = getImageSyncTriggers(application);
	const lastSync = application.lastSyncSource && lastSyncSources[application.lastSyncSource];

	return (
		<>
			<div className="grid grid-cols-1 gap-px overflow-hidden rounded-xl bg-border ring-1 ring-foreground/10 md:grid-cols-2 xl:grid-cols-[1.25fr_1fr_1fr_1fr] [&>div]:min-w-0 [&>div]:rounded-none">
				<InfoCard
					icon={<FolderGit2 className="h-4 w-4" />}
					label={m.applicationInfoRepository()}
					action={
						<Button
							variant="ghost"
							size="icon-sm"
							className="text-muted-foreground hover:text-foreground"
							aria-label={m.openRepository()}
							title={m.openRepository()}
							nativeButton={false}
							render={
								<a href={application.repositoryUrl} target="_blank" rel="noopener noreferrer" />
							}
						>
							<ExternalLink />
						</Button>
					}
				>
					<InfoValue title={application.repositoryName}>
						<a
							href={application.repositoryUrl}
							target="_blank"
							rel="noopener noreferrer"
							className="hover:text-primary"
						>
							{application.repositoryName}
						</a>
					</InfoValue>
					<InfoMeta icon={<GitBranch />} title={application.branch}>
						<span className="font-mono">{application.branch}</span>
					</InfoMeta>
				</InfoCard>
				<InfoCard
					icon={<GitCommit className="h-4 w-4" />}
					label={m.applicationInfoLatestCommit()}
					action={application.commit ? <CopyButton text={application.commit} /> : null}
				>
					<InfoValue className="font-mono" title={application.commit}>
						{application.commit ? shortCommit(application.commit) : "—"}
					</InfoValue>
					{application.commitMessage ? (
						<p
							className="line-clamp-2 text-sm text-muted-foreground"
							title={application.commitMessage}
						>
							{application.commitMessage}
						</p>
					) : null}
				</InfoCard>
				<InfoCard icon={<Server className="h-4 w-4" />} label={m.applicationInfoTargetHost()}>
					<InfoValue title={application.agentName}>{application.agentName}</InfoValue>
				</InfoCard>
				<InfoCard icon={<Clock className="h-4 w-4" />} label={m.applicationInfoLastSync()}>
					{application.lastSyncedAt ? (
						<InfoValue>
							<RelativeTime value={application.lastSyncedAt} />
						</InfoValue>
					) : (
						<InfoValue>{m.never()}</InfoValue>
					)}
					{lastSync ? <InfoMeta icon={<lastSync.icon />}>{lastSync.label()}</InfoMeta> : null}
				</InfoCard>
			</div>

			<div className="flex flex-wrap items-center gap-x-6 gap-y-2 px-1">
				<InfoMeta icon={<SyncTypeIcon syncType={application.repositorySyncType} />}>
					{m.applicationInfoRepositorySync({
						type: syncTypeLabel(application.repositorySyncType),
					})}
				</InfoMeta>
				{imageSyncTriggers ? <InfoMeta icon={<ImageDown />}>{imageSyncTriggers}</InfoMeta> : null}
			</div>
		</>
	);
}

function InfoCard({
	icon,
	label,
	action,
	children,
}: {
	icon: React.ReactNode;
	label: string;
	action?: React.ReactNode;
	children: React.ReactNode;
}) {
	return (
		<Card className="gap-3 bg-card ring-0">
			<CardHeader className="min-h-7 items-center">
				<CardTitle className="flex items-center gap-2 text-sm font-normal text-muted-foreground">
					{icon}
					{label}
				</CardTitle>
				{action ? <CardAction className="row-span-1 -my-1">{action}</CardAction> : null}
			</CardHeader>
			<CardContent className="min-w-0 space-y-2">{children}</CardContent>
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

import { createFileRoute, Link } from "@tanstack/react-router";
import {
	Activity,
	AlertTriangle,
	CircleArrowUp,
	Clock,
	Container,
	LogsIcon,
	Server,
	ShieldAlert,
	Tag,
	Unplug,
} from "lucide-react";
import { useState } from "react";
import ErrorAlert from "@/components/alerts/error-alert";
import { LogsPanel } from "@/components/applications/monitoring/logs-panel";
import { AgentStatusBadge } from "@/components/badges/agent-status-badge";
import { AgentVersionBadge } from "@/components/badges/agent-version-badge";
import { EmptyState } from "@/components/empty-state";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import { PageContainer } from "@/components/page-header";
import { RelativeTime } from "@/components/relative-time";
import { SearchField } from "@/components/search-field";
import {
	Breadcrumb,
	BreadcrumbItem,
	BreadcrumbLink,
	BreadcrumbList,
	BreadcrumbPage,
	BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { buttonVariants } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
import { useDebouncedValue } from "@/hooks/use-debounced-value";
import { AgentStatus, hasAgentLogsCapability, type Agent } from "@/lib/agents";
import { API_BASE, ApiError, useFetch } from "@/lib/api";
import type { StreamHttpErrorHandler } from "@/lib/event-stream";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";

export const Route = createFileRoute("/_authenticated/agents/$id")({
	component: AgentDetailsPage,
	head: () => ({
		meta: [
			{
				title: `${m.pageAgents()} - ${m.details()}`,
			},
		],
	}),
});

const handleAgentLogHttpError: StreamHttpErrorHandler = (status) => {
	switch (status) {
		case 401:
		case 403:
			return "unauthorized";
		case 404:
			return "not_found";
		case 422:
			return "unsupported";
		case 502:
			return "unavailable";
		default:
			return null;
	}
};

function SummaryCard({
	icon,
	label,
	children,
}: {
	icon: React.ReactNode;
	label: string;
	children: React.ReactNode;
}) {
	return (
		<Card className="gap-2 bg-card">
			<CardHeader>
				<CardTitle className="flex items-center gap-2 text-sm font-normal text-muted-foreground">
					{icon}
					{label}
				</CardTitle>
			</CardHeader>
			<CardContent className="min-w-0">{children}</CardContent>
		</Card>
	);
}

function AgentLogsSection({ agent }: { agent: Agent }) {
	const { can } = usePermissions();
	const [filter, setFilter] = useState("");
	const [follow, setFollow] = useState(true);
	const debouncedFilter = useDebouncedValue(filter);

	const canInspect = can("agent", "inspect", agent.id);
	const isOffline = agent.status === AgentStatus.Offline;
	const supportsLogs = hasAgentLogsCapability(agent);
	const dockerUnreachable = agent.status === AgentStatus.Error;
	const canStream = canInspect && !isOffline && supportsLogs && !dockerUnreachable;

	return (
		<Card>
			<CardHeader className="flex flex-wrap items-center justify-between gap-3">
				<CardTitle className="flex items-center gap-2 text-base font-semibold">
					<LogsIcon className="size-4" />
					{m.monitoringLogs()}
				</CardTitle>
				{canStream ? (
					<div className="flex flex-wrap items-center gap-3">
						<SearchField
							value={filter}
							onChange={setFilter}
							label={m.monitoringLogsFilter()}
							placeholder={m.monitoringLogsFilter()}
							className="w-56"
						/>
						<label className="flex items-center gap-2 text-sm">
							<Switch
								checked={follow}
								onCheckedChange={setFollow}
								aria-label={m.monitoringLogsFollow()}
							/>
							{m.monitoringLogsFollow()}
						</label>
					</div>
				) : null}
			</CardHeader>
			<CardContent>
				{!canInspect ? (
					<div className="flex items-start gap-3 text-sm text-muted-foreground">
						<ShieldAlert className="mt-0.5 size-4 shrink-0" />
						<p>{m.agentLogsNoPermission()}</p>
					</div>
				) : isOffline ? (
					<EmptyState
						icon={Unplug}
						tone="destructive"
						title={m.agentLogsOfflineTitle()}
						description={m.agentLogsOfflineDescription()}
					/>
				) : !supportsLogs ? (
					<EmptyState
						icon={CircleArrowUp}
						title={m.agentLogsUnsupportedTitle()}
						description={m.agentLogsUnsupportedDescription()}
					/>
				) : dockerUnreachable ? (
					<EmptyState
						icon={AlertTriangle}
						tone="destructive"
						title={m.agentLogsUnavailableTitle()}
						description={m.agentLogsDockerUnreachableDescription()}
					/>
				) : (
					<LogsPanel
						streamKey={`agent/${agent.id}`}
						baseUrl={`${API_BASE}/agents/${agent.id}/logs/stream`}
						filter={debouncedFilter}
						follow={follow}
						onFollowChange={setFollow}
						onHttpError={handleAgentLogHttpError}
						filterHint={m.agentLogsFilterHint()}
						emptyText={m.agentLogsEmpty()}
						unavailableTitle={m.agentLogsUnavailableTitle()}
						unavailableDescription={m.agentLogsUnavailableDescription()}
					/>
				)}
			</CardContent>
		</Card>
	);
}

function AgentDetailsPage() {
	const { id } = Route.useParams();
	const { data: agent, error, isLoading } = useFetch<Agent>(`/agents/${id}`);

	return (
		<PageContainer>
			<Breadcrumb>
				<BreadcrumbList>
					<BreadcrumbItem>
						<BreadcrumbLink render={<Link to="/agents">{m.pageAgents()}</Link>} />
					</BreadcrumbItem>
					<BreadcrumbSeparator />
					<BreadcrumbItem>
						<BreadcrumbPage>{agent?.name ?? id}</BreadcrumbPage>
					</BreadcrumbItem>
				</BreadcrumbList>
			</Breadcrumb>

			{error && !agent ? (
				error instanceof ApiError && (error.status === 404 || error.status === 403) ? (
					<EmptyState
						icon={Server}
						title={m.agentNotFoundTitle()}
						description={m.agentNotFoundDescription()}
						action={
							<Link to="/agents" className={buttonVariants({ variant: "outline" })}>
								{m.agentBackToAgents()}
							</Link>
						}
					/>
				) : (
					<ErrorAlert
						title={m.agentDetailsLoadFailed()}
						description={error instanceof Error ? error.message : String(error)}
					/>
				)
			) : isLoading || !agent ? (
				<div className="flex flex-col gap-6">
					<Skeleton className="h-10 w-64" />
					<div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
						<Skeleton className="h-24" />
						<Skeleton className="h-24" />
						<Skeleton className="h-24" />
						<Skeleton className="h-24" />
					</div>
					<Skeleton className="h-96 w-full" />
				</div>
			) : (
				<>
					<div className="flex flex-wrap items-center gap-3">
						<div className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-muted ring-1 ring-foreground/5 ring-inset">
							<StaticLucideIcon name={agent.icon} className="size-5 text-primary" />
						</div>
						<h1 className="text-2xl leading-8 font-semibold tracking-tight">{agent.name}</h1>
						<AgentStatusBadge status={agent.status} />
					</div>

					<div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
						<SummaryCard icon={<Activity className="size-4" />} label={m.columnStatus()}>
							<AgentStatusBadge status={agent.status} />
						</SummaryCard>

						<SummaryCard icon={<Clock className="size-4" />} label={m.columnLastSeen()}>
							<span className="text-sm font-medium">
								<RelativeTime value={agent.lastSeen} fallback={m.applicationsAgentsNeverSeen()} />
							</span>
						</SummaryCard>

						<SummaryCard icon={<Tag className="size-4" />} label={m.columnAgentVersion()}>
							<AgentVersionBadge version={agent.version} status={agent.versionStatus} />
						</SummaryCard>

						<SummaryCard icon={<Container className="size-4" />} label={m.columnDockerVersion()}>
							<span className="font-mono text-sm font-medium">
								{agent.dockerVersion ?? m.notAvailableShort()}
							</span>
						</SummaryCard>
					</div>

					<AgentLogsSection agent={agent} />
				</>
			)}
		</PageContainer>
	);
}

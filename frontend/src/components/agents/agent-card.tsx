import { Link } from "@tanstack/react-router";
import { Container } from "lucide-react";
import { AgentVersionBadge } from "@/components/agents/agent-version-badge";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import { AgentIdentity, AgentActions } from "@/components/agents/agent-actions";
import { AgentUpdateButton } from "@/components/agents/agent-update-button";
import { Skeleton } from "@/components/ui/skeleton";
import type { Agent } from "@/lib/agents";
import type { ApplicationListItem } from "@/lib/applications";
import { fleetCategories, getFleetCategory, getStatusIndicator } from "@/lib/fleet";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";
import { ResourceCard } from "@/components/resources/resource-card";
import { statusDotClass } from "@/lib/status-tone";

const maxListedApplications = 3;

function ApplicationList({
	agentId,
	apps,
}: {
	agentId: string;
	apps: ApplicationListItem[] | undefined;
}) {
	if (!apps) {
		return (
			<div className="space-y-2">
				<Skeleton className="h-7 w-full" />
				<Skeleton className="h-7 w-2/3" />
			</div>
		);
	}

	if (apps.length === 0) {
		return (
			<p className="rounded-lg border border-dashed px-3 py-2.5 text-center text-xs text-muted-foreground">
				{m.cardAgentNoApplications()}
			</p>
		);
	}

	// Apps that need attention first, as only the first few are listed.
	const listed = apps
		.map((app) => ({ app, category: getFleetCategory(app) }))
		.sort(
			(a, b) =>
				fleetCategories.indexOf(a.category) - fleetCategories.indexOf(b.category) ||
				a.app.name.localeCompare(b.app.name),
		)
		.slice(0, maxListedApplications);

	return (
		<ul className="-mx-2">
			{listed.map(({ app }) => {
				const status = getStatusIndicator(app);
				return (
					<li key={app.id}>
						<Link
							to="/applications/$id"
							params={{ id: app.id }}
							className="relative z-10 flex items-center gap-2.5 rounded-md px-2 py-1.5 outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring"
						>
							<StaticLucideIcon name={app.icon} className="size-4 shrink-0 text-muted-foreground" />
							<span className="min-w-0 flex-1 truncate">{app.name}</span>
							<span className="flex shrink-0 items-center gap-1.5 text-xs text-muted-foreground">
								{status.label()}
								<span className={cn("size-1.5 rounded-full", statusDotClass[status.tone])} />
							</span>
						</Link>
					</li>
				);
			})}
			{apps.length > maxListedApplications ? (
				<li>
					<Link
						to="/applications"
						search={{ agent: agentId }}
						className="relative z-10 block px-2 pt-1 text-xs text-muted-foreground hover:text-foreground"
					>
						{m.applicationsAttentionMore({ count: apps.length - maxListedApplications })}
					</Link>
				</li>
			) : null}
		</ul>
	);
}

export function AgentCard({
	agent,
	apps,
}: {
	agent: Agent;
	apps: ApplicationListItem[] | undefined;
}) {
	return (
		<ResourceCard
			identity={<AgentIdentity agent={agent} card />}
			actions={<AgentActions agent={agent} />}
			footer={
				<>
					<span className="flex min-w-0 items-center gap-1.5">
						<Container className="size-3.5 shrink-0" />
						<span className="truncate">
							Docker{" "}
							<span className="font-mono">{agent.dockerVersion ?? m.notAvailableShort()}</span>
						</span>
					</span>
					<span className="relative flex shrink-0 items-center gap-2">
						<AgentUpdateButton agent={agent} />
						<AgentVersionBadge version={agent.version} status={agent.versionStatus} />
					</span>
				</>
			}
		>
			<div className="mb-2 flex items-baseline justify-between text-xs text-muted-foreground">
				<span>{m.navApplications()}</span>
				{apps ? <span className="tabular-nums">{apps.length}</span> : null}
			</div>
			<ApplicationList agentId={agent.id} apps={apps} />
		</ResourceCard>
	);
}

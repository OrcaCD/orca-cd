import { Link } from "@tanstack/react-router";
import { Activity, History, Settings } from "lucide-react";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import { DropdownMenuItem } from "@/components/ui/dropdown-menu";
import type { ApplicationListItem } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { ResourceIdentity, ResourceMenu } from "@/components/resources/resource-actions";

export function ApplicationIdentity({
	app,
	card = false,
}: {
	app: ApplicationListItem;
	card?: boolean;
}) {
	const source = `${app.repositoryName} @ ${app.branch}`;
	return (
		<ResourceIdentity
			card={card}
			name={app.name}
			details={{ to: "/applications/$id", id: app.id }}
			icon={<StaticLucideIcon name={app.icon} className="size-5" />}
			subtitle={
				card && (
					<span className="font-mono text-[0.6875rem]" title={source}>
						{source}
					</span>
				)
			}
		/>
	);
}

export function ApplicationActions({ app }: { app: ApplicationListItem }) {
	const params = { id: app.id };
	return (
		<ResourceMenu name={app.name} details={{ to: "/applications/$id", id: app.id }}>
			<DropdownMenuItem
				render={
					<Link to="/applications/$id/health" params={params}>
						<Activity />
						{m.healthTitle()}
					</Link>
				}
			/>
			<DropdownMenuItem
				render={
					<Link to="/applications/$id/history" params={params}>
						<History />
						{m.applicationHistory()}
					</Link>
				}
			/>
			<DropdownMenuItem
				render={
					<Link to="/applications/$id/settings/general" params={params}>
						<Settings />
						{m.settings()}
					</Link>
				}
			/>
		</ResourceMenu>
	);
}

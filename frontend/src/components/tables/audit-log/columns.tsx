import type { ColumnDef } from "@tanstack/react-table";
import { Link } from "@tanstack/react-router";
import { Blobatar } from "@blobatar/react";
import {
	Box,
	ChevronDown,
	Fingerprint,
	GitBranch,
	Hourglass,
	IdCard,
	KeyRound,
	Settings,
	ShieldUser,
	User as UserIcon,
} from "lucide-react";
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { StaticLucideIcon } from "@/components/lucide-icon-picker";
import { LocaleDateTime } from "@/components/relative-time";
import {
	auditEventLabel,
	auditTargetDisplayName,
	auditTargetTypeLabel,
	TargetType,
	type AuditLog,
} from "@/lib/audit-log";
import { useAuth } from "@/lib/auth";
import { m } from "@/lib/paraglide/messages";
import { getLocale } from "@/lib/paraglide/runtime";
import {
	getGitProviderIconClass,
	getGitProviderIconPath,
	type RepositoryProvider,
} from "@/lib/repositories";
import { cn } from "@/lib/utils";
import { auditLogTableFeatures } from "./table-features";

const repositoryProviders = new Set<string>([
	"github",
	"gitlab",
	"generic",
	"bitbucket",
	"azure_devops",
	"gitea",
]);

function isRepositoryProvider(value: string | null | undefined): value is RepositoryProvider {
	return typeof value === "string" && repositoryProviders.has(value);
}

function AuditActorCell({ log }: { log: AuditLog }) {
	const { auth } = useAuth();
	// Null for system events and once the user was deleted
	const user = log.user;
	const isSelf = user !== null && user.id === auth.profile?.id;

	return (
		<div className="flex items-center gap-2.5 min-w-0">
			{user ? (
				<Avatar className="size-7 shrink-0 after:pointer-events-none">
					<AvatarImage src={isSelf ? auth.profile?.picture : undefined} alt={user.name} />
					<AvatarFallback>
						<Blobatar name={user.id} className="size-7" />
					</AvatarFallback>
				</Avatar>
			) : (
				<Avatar className="size-7 shrink-0">
					<AvatarFallback>
						<UserIcon className="size-3.5 text-muted-foreground" />
					</AvatarFallback>
				</Avatar>
			)}
			<div className="flex min-w-0 flex-col">
				<div className="flex items-center gap-1.5 min-w-0">
					{user ? (
						<span className="truncate font-medium text-foreground">{user.name}</span>
					) : (
						<span className="text-muted-foreground">—</span>
					)}
					{isSelf && (
						<Badge variant="outline" className="h-5 px-1.5 text-[11px]">
							{m.you()}
						</Badge>
					)}
				</div>
				{log.apiTokenId && (
					<InfoTooltip>
						<InfoTooltipTrigger
							nativeButton
							render={
								<button
									type="button"
									onClick={(e) => e.stopPropagation()}
									className="inline-flex w-fit max-w-full items-center gap-1 text-xs text-muted-foreground hover:text-foreground cursor-help"
								/>
							}
						>
							<KeyRound className="size-3 shrink-0" />
							<span className="truncate">
								{log.apiTokenName
									? m.auditLogViaApiTokenNamed({ name: log.apiTokenName })
									: m.auditLogViaApiTokenLabel()}
							</span>
						</InfoTooltipTrigger>
						<InfoTooltipContent>
							{log.apiTokenName
								? m.auditLogApiTokenNamed({ name: log.apiTokenName, id: log.apiTokenId })
								: m.auditLogApiTokenId({ id: log.apiTokenId })}
						</InfoTooltipContent>
					</InfoTooltip>
				)}
			</div>
		</div>
	);
}

function AuditTargetIcon({ log }: { log: AuditLog }) {
	const deleted = Boolean(log.targetDeleted);
	const mutedContainer =
		"flex size-6 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground";
	const activeContainer =
		"flex size-6 shrink-0 items-center justify-center rounded-md bg-primary/10 text-primary";

	switch (log.targetType) {
		case TargetType.Application:
			return (
				<span className={deleted ? mutedContainer : activeContainer} aria-hidden="true">
					<StaticLucideIcon name={log.targetIcon || "box"} className="size-3.5" />
				</span>
			);
		case TargetType.Agent:
			return (
				<span className={deleted ? mutedContainer : activeContainer} aria-hidden="true">
					<StaticLucideIcon name={log.targetIcon || "server"} className="size-3.5" />
				</span>
			);
		case TargetType.Repository:
			if (!deleted && isRepositoryProvider(log.targetIcon)) {
				return (
					<span
						className="flex size-6 shrink-0 items-center justify-center rounded-md bg-muted/60"
						aria-hidden="true"
					>
						<img
							src={getGitProviderIconPath(log.targetIcon)}
							alt=""
							className={cn("size-4", getGitProviderIconClass(log.targetIcon))}
						/>
					</span>
				);
			}
			return (
				<span className={mutedContainer} aria-hidden="true">
					<GitBranch className="size-3.5" />
				</span>
			);
		case TargetType.User:
			if (!deleted && log.targetId) {
				return (
					<Avatar className="size-6 shrink-0 after:pointer-events-none" aria-hidden="true">
						<AvatarFallback>
							<Blobatar name={log.targetId} className="size-6" />
						</AvatarFallback>
					</Avatar>
				);
			}
			return (
				<Avatar className="size-6 shrink-0" aria-hidden="true">
					<AvatarFallback>
						<UserIcon className="size-3.5 text-muted-foreground" />
					</AvatarFallback>
				</Avatar>
			);
		case TargetType.OidcProvider:
			return (
				<span className={mutedContainer} aria-hidden="true">
					<IdCard className="size-3.5" />
				</span>
			);
		case TargetType.Role:
			return (
				<span className={mutedContainer} aria-hidden="true">
					<ShieldUser className="size-3.5" />
				</span>
			);
		case TargetType.ApiToken:
			return (
				<span className={mutedContainer} aria-hidden="true">
					<KeyRound className="size-3.5" />
				</span>
			);
		case TargetType.Passkey:
			return (
				<span className={mutedContainer} aria-hidden="true">
					<Fingerprint className="size-3.5" />
				</span>
			);
		case TargetType.Settings:
			return (
				<span className={mutedContainer} aria-hidden="true">
					{log.targetId === "release-age" ? (
						<Hourglass className="size-3.5" />
					) : (
						<Settings className="size-3.5" />
					)}
				</span>
			);
		default:
			return (
				<span className={mutedContainer} aria-hidden="true">
					<Box className="size-3.5" />
				</span>
			);
	}
}

function AuditResourceCell({ log }: { log: AuditLog }) {
	const displayName = auditTargetDisplayName(log);
	if (!displayName && !log.targetId) {
		return <span className="text-muted-foreground">—</span>;
	}

	const labelClass = cn(
		"truncate max-w-64",
		log.targetDeleted ? "text-muted-foreground" : "font-medium text-foreground",
	);
	const linkClass =
		"truncate max-w-64 font-medium text-foreground underline-offset-2 hover:text-primary hover:underline";

	let label: React.ReactNode;
	if (displayName) {
		if (!log.targetDeleted && log.targetId && log.targetType === TargetType.Application) {
			label = (
				<Link
					to="/applications/$id"
					params={{ id: log.targetId }}
					onClick={(e) => e.stopPropagation()}
					className={linkClass}
				>
					{displayName}
				</Link>
			);
		} else if (!log.targetDeleted && log.targetId && log.targetType === TargetType.Agent) {
			label = (
				<Link
					to="/agents/$id"
					params={{ id: log.targetId }}
					onClick={(e) => e.stopPropagation()}
					className={linkClass}
				>
					{displayName}
				</Link>
			);
		} else if (!log.targetDeleted && log.targetId && log.targetType === TargetType.Repository) {
			label = (
				<Link
					to="/repositories/$id/settings/auth"
					params={{ id: log.targetId }}
					onClick={(e) => e.stopPropagation()}
					className={linkClass}
				>
					{displayName}
				</Link>
			);
		} else if (log.targetType === TargetType.Settings && log.targetId === "release-age") {
			label = (
				<Link to="/admin/release-age" onClick={(e) => e.stopPropagation()} className={linkClass}>
					{displayName}
				</Link>
			);
		} else {
			label = <span className={labelClass}>{displayName}</span>;
		}
	} else {
		label = (
			<span className="truncate max-w-44 font-mono text-xs text-muted-foreground">
				{log.targetId}
			</span>
		);
	}

	return (
		<div className="flex items-center gap-2.5 min-w-0" title={auditTargetTypeLabel(log.targetType)}>
			<AuditTargetIcon log={log} />
			{label}
		</div>
	);
}

export const columns: ColumnDef<typeof auditLogTableFeatures, AuditLog>[] = [
	{
		id: "eventType",
		accessorKey: "eventType",
		header: () => m.columnEvent(),
		cell: ({ row }) => (
			<span className="font-medium text-foreground">
				{auditEventLabel(row.original.eventType, row.original.targetType)}
			</span>
		),
	},
	{
		id: "user",
		header: () => m.auditLogColumnPerformedBy(),
		cell: ({ row }) => <AuditActorCell log={row.original} />,
	},
	{
		id: "resource",
		header: () => m.auditLogColumnResource(),
		cell: ({ row }) => <AuditResourceCell log={row.original} />,
	},
	{
		id: "createdAt",
		accessorKey: "createdAt",
		header: () => <div className="text-right">{m.auditLogColumnTime()}</div>,
		cell: ({ row }) => {
			const dateStr = row.original.createdAt;
			if (!dateStr) {
				return <div className="text-right text-muted-foreground">—</div>;
			}

			const date = new Date(dateStr);
			if (Number.isNaN(date.getTime())) {
				return <div className="text-right text-xs font-mono text-muted-foreground">{dateStr}</div>;
			}

			const timeFormatter = new Intl.DateTimeFormat(getLocale(), { timeStyle: "short" });
			return (
				<div className="flex justify-end">
					<InfoTooltip>
						<InfoTooltipTrigger
							render={<time dateTime={date.toISOString()} />}
							nativeButton={false}
							onClick={(e) => e.stopPropagation()}
							className="cursor-help text-sm text-muted-foreground tabular-nums whitespace-nowrap"
						>
							{timeFormatter.format(date)}
						</InfoTooltipTrigger>
						<InfoTooltipContent>
							<LocaleDateTime date={date} />
						</InfoTooltipContent>
					</InfoTooltip>
				</div>
			);
		},
	},
	{
		id: "expand",
		header: () => null,
		cell: ({ row }) => (
			<div className="flex justify-end">
				<Button
					variant="ghost"
					size="icon-sm"
					aria-expanded={row.getIsExpanded()}
					aria-label={m.auditLogToggleDetails()}
					onClick={(e) => {
						e.stopPropagation();
						row.toggleExpanded();
					}}
					className="text-muted-foreground"
				>
					<ChevronDown
						className={cn(
							"size-4 transition-transform duration-150",
							row.getIsExpanded() && "rotate-180",
						)}
					/>
				</Button>
			</div>
		),
	},
];

import { ArrowRight, Info, LoaderCircle } from "lucide-react";
import ErrorAlert from "@/components/alerts/error-alert";
import { ManagedSettingHint } from "@/components/applications/managed-setting-hint";
import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import {
	ServiceReleaseAge,
	ServiceReleaseAgeSwitch,
} from "@/components/release-age/service-release-age";
import { ServiceAutoUpdateSwitch } from "@/components/release-age/service-auto-update";
import { RelativeTime } from "@/components/relative-time";
import { Badge } from "@/components/ui/badge";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { Skeleton } from "@/components/ui/skeleton";
import {
	Table,
	TableBody,
	TableCell,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table";
import { useNow } from "@/hooks/use-now";
import { useFetch } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import { isManaged, type Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { usePermissions } from "@/lib/permissions";
import {
	effectiveMinimumSeconds,
	formatReleaseAge,
	ImageUpdateStatus,
	imageVersionLabel,
	usesGlobalMinimum,
	type GlobalReleaseAgeSettings,
	type ImageUpdate,
	type ImageUpdates,
} from "@/lib/release-age";
import { cn } from "@/lib/utils";

// UpcomingUpdates lists the update state of every service image. The automatic
// updates of each service can be turned off here, and its minimum release age
// raised above the global one.
export function UpcomingUpdates({
	application,
	onUpdated,
}: {
	application: Application | undefined;
	onUpdated: (application: Application) => Promise<unknown>;
}) {
	const { data: global, error: globalError } =
		useFetch<GlobalReleaseAgeSettings>("/settings/release-age");
	const { data: updates, error: updatesError } = useFetch<ImageUpdates>(
		application ? `/applications/${application.id}/image-updates` : null,
	);
	const { can } = usePermissions();
	const { auth } = useAuth();
	const canOverride =
		application !== undefined && can("application", "pull_images", application.id);

	const loadError = updatesError ?? globalError;
	const policy =
		application && global
			? {
					age: effectiveMinimumSeconds(application, global),
					inherited: usesGlobalMinimum(application, global),
				}
			: undefined;

	return (
		<Card>
			<CardHeader>
				<div className="flex flex-wrap items-start justify-between gap-2">
					<div className="space-y-1.5">
						<CardTitle>{m.upcomingUpdatesTitle()}</CardTitle>
						<CardDescription>{m.upcomingUpdatesDescription()}</CardDescription>
					</div>
					{updates?.checkedAt && (
						<p className="text-muted-foreground text-sm">
							{m.upcomingUpdatesLastCheck()} <RelativeTime value={updates.checkedAt} />
						</p>
					)}
				</div>
				{policy && (
					<p className="text-muted-foreground text-sm">
						{m.upcomingUpdatesPolicy({ age: formatReleaseAge(policy.age) })}
						{policy.inherited && <span> ({m.upcomingUpdatesPolicyGlobal()})</span>}
					</p>
				)}
			</CardHeader>
			<Separator />
			<CardContent className="space-y-4">
				{updates?.checkError && (
					<ErrorAlert title={m.upcomingUpdatesCheckFailed()} description={updates.checkError} />
				)}
				{loadError ? (
					<ErrorAlert
						title={m.upcomingUpdatesLoadFailed()}
						description={loadError instanceof Error ? loadError.message : undefined}
					/>
				) : !application || !updates || !policy || !global ? (
					<Skeleton className="h-32 w-full" />
				) : updates.images.length === 0 ? (
					<EmptyUpdates
						checked={updates.checkedAt !== null}
						checking={updates.checkRequested && !updates.checkError}
					/>
				) : (
					<div className="overflow-x-auto">
						<Table className="min-w-5xl table-fixed">
							<TableHeader>
								<TableRow>
									<TableHead className="w-28">{m.upcomingUpdatesAutoUpdate()}</TableHead>
									<TableHead>{m.upcomingUpdatesImage()}</TableHead>
									<TableHead>{m.upcomingUpdatesVersion()}</TableHead>
									<TableHead>{m.upcomingUpdatesPushed()}</TableHead>
									<TableHead className="w-52">{m.upcomingUpdatesStatus()}</TableHead>
									<TableHead className="w-56">{m.upcomingUpdatesMinimumAge()}</TableHead>
									<TableHead className="w-24">{m.upcomingUpdatesWait()}</TableHead>
								</TableRow>
							</TableHeader>
							<TableBody>
								{updates.images.map((image) => {
									const managed = isManaged(
										application,
										`releaseAge.serviceOverrides.${image.service}`,
									);
									const autoUpdateManaged = isManaged(
										application,
										`autoUpdate.services.${image.service}`,
									);
									const autoUpdateOff = application.autoUpdate.disabledServices.includes(
										image.service,
									);
									return (
										<TableRow key={image.service}>
											<TableCell className="whitespace-normal">
												<ServiceAutoUpdateSwitch
													applicationId={application.id}
													service={image.service}
													enabled={!autoUpdateOff}
													disabled={!canOverride || autoUpdateManaged}
													onUpdated={onUpdated}
												/>
												{autoUpdateManaged && <ManagedSettingHint />}
											</TableCell>
											<TableCell className={cn(autoUpdateOff && "opacity-60")}>
												<div className="font-medium">{image.service}</div>
												<div
													className="text-muted-foreground truncate font-mono text-xs"
													title={image.image}
												>
													{image.image}
												</div>
											</TableCell>
											<TableCell className={cn(autoUpdateOff && "opacity-60")}>
												<VersionCell image={image} />
											</TableCell>
											<TableCell className={cn("whitespace-normal", autoUpdateOff && "opacity-60")}>
												<PushedCell image={image} />
											</TableCell>
											{/* Long statuses wrap instead of running into the next column */}
											<TableCell className="whitespace-normal [&_[data-slot=badge]]:h-auto [&_[data-slot=badge]]:whitespace-normal">
												<StatusCell image={image} />
											</TableCell>
											<TableCell className="whitespace-normal">
												<ServiceReleaseAge
													applicationId={application.id}
													service={image.service}
													override={application.releaseAge.serviceOverrides[image.service]}
													appAge={policy.age}
													globalAge={global.minimumSeconds}
													isAdmin={auth.profile?.isAdmin ?? false}
													disabled={!canOverride || managed || autoUpdateOff}
													onUpdated={onUpdated}
												/>
												{managed && <ManagedSettingHint />}
											</TableCell>
											<TableCell>
												<ServiceReleaseAgeSwitch
													applicationId={application.id}
													service={image.service}
													override={application.releaseAge.serviceOverrides[image.service]}
													isAdmin={auth.profile?.isAdmin ?? false}
													disabled={!canOverride || managed || autoUpdateOff}
													onUpdated={onUpdated}
												/>
											</TableCell>
										</TableRow>
									);
								})}
							</TableBody>
						</Table>
					</div>
				)}

				<div className="flex gap-2 rounded-md bg-muted/50 p-3 text-xs text-muted-foreground">
					<Info className="mt-0.5 h-4 w-4 shrink-0" />
					<div className="space-y-1">
						<p>{m.releaseAgePushTimeInfo()}</p>
						<p>
							{m.releaseAgeServiceInfo()}{" "}
							<code className="font-mono text-foreground">x-orcacd</code>
						</p>
						<p>
							{m.autoUpdateServiceInfo()}{" "}
							<code className="font-mono text-foreground">x-orcacd</code>
						</p>
					</div>
				</div>
			</CardContent>
		</Card>
	);
}

function EmptyUpdates({ checked, checking }: { checked: boolean; checking: boolean }) {
	if (checking) {
		return (
			<p className="text-muted-foreground flex items-center justify-center gap-2 py-6 text-sm">
				<LoaderCircle className="h-4 w-4 motion-safe:animate-spin" />
				{m.upcomingUpdatesChecking()}
			</p>
		);
	}
	return (
		<p className="text-muted-foreground py-6 text-center text-sm">
			{checked ? m.upcomingUpdatesNoImages() : m.upcomingUpdatesEmpty()}
		</p>
	);
}

// Versions come from a label the publisher sets, so they can be of any length.
function VersionCell({ image }: { image: ImageUpdate }) {
	const current = imageVersionLabel(image.image, image.currentVersion, image.currentDigest);
	if (!image.newDigest) {
		return (
			<span className="block truncate font-mono text-xs" title={current}>
				{current}
			</span>
		);
	}
	const next = imageVersionLabel(image.image, image.newVersion, image.newDigest);
	return (
		<span
			className="flex items-center gap-1 font-mono text-xs"
			title={`${current} → ${next}\n${image.newDigest}`}
		>
			<span className="text-muted-foreground truncate">{current}</span>
			<ArrowRight className="h-3 w-3 shrink-0" />
			<span className="truncate font-medium">{next}</span>
		</span>
	);
}

function PushedCell({ image }: { image: ImageUpdate }) {
	if (!image.pushedAt) {
		return <span className="text-muted-foreground">–</span>;
	}
	return (
		<span className="inline-flex items-center gap-1 text-sm">
			<RelativeTime value={image.pushedAt} />
			{image.firstSeen && (
				<InfoTooltip>
					<InfoTooltipTrigger className="text-muted-foreground cursor-help text-xs underline decoration-dotted">
						{m.upcomingUpdatesFirstSeen()}
					</InfoTooltipTrigger>
					<InfoTooltipContent>{m.upcomingUpdatesFirstSeenDescription()}</InfoTooltipContent>
				</InfoTooltip>
			)}
		</span>
	);
}

function StatusCell({ image }: { image: ImageUpdate }) {
	const now = useNow();

	switch (image.status) {
		case ImageUpdateStatus.Waiting: {
			const pushed = image.pushedAt ? new Date(image.pushedAt).getTime() : now;
			const eligible = image.eligibleAt ? new Date(image.eligibleAt).getTime() : now;
			const remaining = eligible - now;
			const progress =
				eligible > pushed ? Math.min(1, Math.max(0, (now - pushed) / (eligible - pushed))) : 1;
			return (
				<div className="space-y-1.5" title={image.reason}>
					<Badge
						variant="outline"
						className="border-amber-500/40 bg-amber-500/10 text-amber-600 dark:text-amber-400"
					>
						{remaining > 0 ? (
							<RelativeTime
								value={image.eligibleAt}
								future
								format={(relative) => m.imageUpdateStatusWaiting({ remaining: relative })}
							/>
						) : (
							m.imageUpdateStatusWaitingDue()
						)}
					</Badge>
					<div
						className="h-1.5 overflow-hidden rounded-full bg-muted"
						role="progressbar"
						aria-valuemin={0}
						aria-valuemax={100}
						aria-valuenow={Math.round(progress * 100)}
					>
						<div
							className="h-full rounded-full bg-amber-500"
							style={{ width: `${progress * 100}%` }}
						/>
					</div>
				</div>
			);
		}
		case ImageUpdateStatus.Available:
			return (
				<Badge
					variant="outline"
					className="border-sky-500/40 bg-sky-500/10 text-sky-600 dark:text-sky-400"
				>
					{m.imageUpdateStatusAvailable()}
				</Badge>
			);
		case ImageUpdateStatus.Updated:
			return <Badge variant="success">{m.imageUpdateStatusUpdated()}</Badge>;
		case ImageUpdateStatus.Disabled:
			return (
				<Badge
					variant="outline"
					className="text-muted-foreground"
					title={m.autoUpdateServiceOffDescription()}
				>
					{m.imageUpdateStatusDisabled()}
				</Badge>
			);
		case ImageUpdateStatus.Blocked:
		case ImageUpdateStatus.Failed:
			return (
				<div className="space-y-1">
					<Badge variant="destructive">
						{image.status === ImageUpdateStatus.Blocked
							? m.imageUpdateStatusBlocked()
							: m.imageUpdateStatusFailed()}
					</Badge>
					{image.reason && (
						<p className="text-muted-foreground line-clamp-2 text-xs" title={image.reason}>
							{image.reason}
						</p>
					)}
				</div>
			);
		default:
			return <Badge variant="outline">{m.imageUpdateStatusUpToDate()}</Badge>;
	}
}

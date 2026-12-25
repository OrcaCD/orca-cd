import { createFileRoute } from "@tanstack/react-router";
import { Check, CircleCheck, ClipboardCopy, RotateCw, TriangleAlert } from "lucide-react";
import { useState } from "react";
import ErrorAlert from "@/components/alerts/error-alert";
import { CardStackSkeleton } from "@/components/resources/collection-states";
import { DatabaseCard, MaintenanceCard, WorkersCard } from "@/components/diagnostics/detail-cards";
import {
	DiagnosticsAttentionCard,
	QuietConfigNotes,
} from "@/components/diagnostics/diagnostics-attention";
import { ConnectionsCard, ProcessCard, QueueCard } from "@/components/diagnostics/pulse-cards";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { toast } from "@/components/ui/toast";
import { useStoredChoice } from "@/hooks/use-stored-choice";
import { useFetch } from "@/lib/api";
import { useAuth } from "@/lib/auth";
import type { AdminDiagnostics } from "@/lib/diagnostics";
import { detectDiagnosticsIssues } from "@/lib/diagnostics-issues";
import { buildDiagnosticsReport } from "@/lib/diagnostics-report";
import { useCopied } from "@/hooks/use-copied";
import { m } from "@/lib/paraglide/messages";
import { getLocale } from "@/lib/paraglide/runtime";
import { cn } from "@/lib/utils";

export const Route = createFileRoute("/_authenticated/admin/diagnostics")({
	component: AdminDiagnosticsPage,
	head: () => ({
		meta: [
			{
				title: `${m.admin()} - ${m.diagnostics()}`,
			},
		],
	}),
});

const autoRefreshChoices = ["off", "5s"] as const;

function AdminDiagnosticsPage() {
	const { auth } = useAuth();
	const [autoRefresh, setAutoRefresh] = useStoredChoice(
		"orca-diagnostics-auto-refresh",
		autoRefreshChoices,
		"off",
	);
	const isDemo = Boolean(auth.profile?.demo);

	const { data, error, isLoading, mutate } = useFetch<AdminDiagnostics>("/admin/diagnostics", {
		refreshInterval: !isDemo && autoRefresh === "5s" ? 5000 : 0,
		revalidateOnFocus: false,
	});

	const [manualRefreshing, setManualRefreshing] = useState(false);
	const [copied, markCopied] = useCopied();
	const [fallbackReport, setFallbackReport] = useState<string | null>(null);

	const handleManualRefresh = async () => {
		setManualRefreshing(true);
		try {
			await mutate();
		} catch {
			// SWR records fetch failures in `error`.
		} finally {
			setManualRefreshing(false);
		}
	};

	const handleCopyReport = async () => {
		if (!data) {
			return;
		}
		const report = buildDiagnosticsReport(data);
		try {
			// Also fails over HTTP, where there is no clipboard.
			await navigator.clipboard.writeText(report);
		} catch {
			setFallbackReport(report);
			return;
		}
		markCopied();
		toast.add({ type: "success", title: m.diagnosticsCopySuccess() });
	};

	const issues = data ? detectDiagnosticsIssues(data) : [];
	const refreshFailed = Boolean(error && data);
	const initialLoading = isLoading && !data;
	const updatedDate = data ? new Date(data.generatedAt) : null;
	const updatedLabel =
		updatedDate && !Number.isNaN(updatedDate.getTime())
			? updatedDate.toLocaleTimeString(getLocale())
			: "—";

	return (
		<div className="flex flex-col gap-6">
			<div className="flex flex-wrap items-center justify-between gap-3">
				<div className="flex min-h-8 items-center gap-2">
					{refreshFailed ? (
						<span className="flex items-center gap-1.5 text-xs font-medium text-amber-700 dark:text-amber-400">
							<TriangleAlert className="size-3.5 shrink-0" aria-hidden="true" />
							{m.diagnosticsRefreshFailed()}
						</span>
					) : data && issues.length === 0 ? (
						<span className="flex items-center gap-1.5 text-xs font-medium text-emerald-700 dark:text-emerald-400">
							<CircleCheck className="size-3.5 shrink-0" aria-hidden="true" />
							{m.diagnosticsNoIssues()}
						</span>
					) : null}
				</div>

				<div className="flex flex-wrap items-center gap-2">
					{data?.demo ? <Badge variant="secondary">{m.diagnosticsSampleData()}</Badge> : null}
					{data ? (
						<span className="text-muted-foreground text-xs tabular-nums">
							{m.diagnosticsUpdatedAt({ time: updatedLabel })}
						</span>
					) : null}

					{!isDemo && !data?.demo ? (
						<div className="flex items-center gap-1.5">
							<span className="text-muted-foreground hidden text-xs sm:inline">
								{m.diagnosticsAutoRefresh()}
							</span>
							<ToggleGroup
								variant="outline"
								size="sm"
								spacing={0}
								disabled={initialLoading}
								aria-label={m.diagnosticsAutoRefresh()}
								value={[autoRefresh]}
								onValueChange={([value]) => {
									const next = autoRefreshChoices.find((choice) => choice === value);
									if (next) {
										setAutoRefresh(next);
									}
								}}
							>
								<ToggleGroupItem value="off">{m.diagnosticsAutoRefreshOff()}</ToggleGroupItem>
								<ToggleGroupItem value="5s">{m.diagnosticsAutoRefresh5s()}</ToggleGroupItem>
							</ToggleGroup>
						</div>
					) : null}

					<Button
						variant="outline"
						size="sm"
						disabled={initialLoading || manualRefreshing}
						aria-label={m.diagnosticsRefresh()}
						onClick={() => void handleManualRefresh()}
					>
						<RotateCw className={cn(manualRefreshing && "motion-safe:animate-spin")} />
						<span className="max-sm:hidden">{m.diagnosticsRefresh()}</span>
					</Button>

					<Button
						variant="outline"
						size="sm"
						disabled={!data}
						aria-label={m.diagnosticsCopyReport()}
						onClick={() => void handleCopyReport()}
					>
						{copied ? <Check /> : <ClipboardCopy />}
						<span className="max-sm:hidden">
							{copied ? m.diagnosticsCopied() : m.diagnosticsCopyReport()}
						</span>
					</Button>
				</div>
			</div>

			{initialLoading ? (
				<>
					<CardStackSkeleton
						label={m.diagnosticsLoading()}
						heights={["h-48", "h-48", "h-48"]}
						className="lg:grid-cols-2 xl:grid-cols-3"
					/>
					<CardStackSkeleton heights={["h-72", "h-72"]} className="xl:grid-cols-[3fr_2fr]" />
				</>
			) : error && !data ? (
				<div className="space-y-3">
					<ErrorAlert title={m.diagnosticsLoadFailed()} error={error} />
					<Button variant="outline" size="sm" onClick={() => void mutate()}>
						<RotateCw />
						{m.diagnosticsRetry()}
					</Button>
				</div>
			) : data ? (
				<>
					{issues.length > 0 ? <DiagnosticsAttentionCard items={issues} /> : null}

					<QuietConfigNotes data={data} />

					<div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-3">
						<ProcessCard process={data.process} />
						<QueueCard queue={data.queue} />
						<ConnectionsCard connections={data.connections} />
					</div>

					<div className="grid gap-4 xl:grid-cols-[3fr_2fr]">
						<DatabaseCard database={data.database} />
						<div className="grid gap-4 lg:grid-cols-2 xl:grid-cols-1">
							<WorkersCard workers={data.workers} generatedAt={data.generatedAt} />
							<MaintenanceCard maintenance={data.maintenance} />
						</div>
					</div>
				</>
			) : null}

			<ResponsiveDialog
				open={fallbackReport !== null}
				onOpenChange={(open) => {
					if (!open) {
						setFallbackReport(null);
					}
				}}
			>
				<ResponsiveDialogContent className="sm:max-w-2xl">
					<ResponsiveDialogHeader>
						<ResponsiveDialogTitle>{m.diagnosticsCopyDialogTitle()}</ResponsiveDialogTitle>
						<ResponsiveDialogDescription>
							{m.diagnosticsCopyDialogDescription()}
						</ResponsiveDialogDescription>
					</ResponsiveDialogHeader>
					<textarea
						readOnly
						aria-label={m.diagnosticsCopyDialogTitle()}
						value={fallbackReport ?? ""}
						onFocus={(e) => e.currentTarget.select()}
						className="bg-muted text-foreground border-input h-72 w-full resize-none rounded-md border p-3 font-mono text-xs focus:outline-none"
					/>
				</ResponsiveDialogContent>
			</ResponsiveDialog>
		</div>
	);
}

import { Link } from "@tanstack/react-router";
import { ArrowRight, Info, TriangleAlert } from "lucide-react";
import { Mono } from "@/components/mono";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import type { AdminDiagnostics } from "@/lib/diagnostics";
import { m } from "@/lib/paraglide/messages";
import { cn } from "@/lib/utils";
import type { DiagnosticsIssue } from "@/lib/diagnostics-issues";

const MAX_ATTENTION_ITEMS = 5;

const pageLabels: Record<NonNullable<DiagnosticsIssue["page"]>, () => string> = {
	"/agents": () => m.navAgents(),
	"/admin/system-info": () => m.adminSystemInfo(),
};

export function DiagnosticsAttentionCard({ items }: { items: DiagnosticsIssue[] }) {
	return (
		<Card className="gap-0 py-0 ring-amber-500/35 dark:ring-amber-400/25">
			<div className="flex items-center gap-2 border-b border-amber-500/20 bg-amber-500/8 px-4 py-2.5 dark:bg-amber-400/6">
				<TriangleAlert
					className="size-4 shrink-0 text-amber-600 dark:text-amber-400"
					aria-hidden="true"
				/>
				<h2 className="text-sm font-medium">
					{items.length === 1
						? m.diagnosticsAttentionSingle()
						: m.diagnosticsAttentionMultiple({ count: items.length })}
				</h2>
			</div>
			<ul className="divide-y">
				{items.slice(0, MAX_ATTENTION_ITEMS).map((item) => (
					<li
						key={item.id}
						className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-2.5"
					>
						<div className="flex min-w-0 flex-1 items-center gap-2.5">
							<span
								className={cn(
									"size-2 shrink-0 rounded-full",
									item.severity === "error"
										? "bg-red-500 dark:bg-red-400"
										: "bg-amber-500 dark:bg-amber-400",
								)}
								aria-hidden="true"
							/>
							<div className="flex min-w-0 flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
								<span className="text-sm font-medium">{item.title}</span>
								<span
									className="text-muted-foreground min-w-0 truncate text-xs"
									title={item.reason}
								>
									{item.reason}
								</span>
							</div>
						</div>
						<div className="flex shrink-0 items-center gap-2">
							{item.envVar ? <Mono>{item.envVar}</Mono> : null}
							{item.page ? (
								<Button
									variant="ghost"
									size="sm"
									nativeButton={false}
									render={<Link to={item.page} />}
								>
									<span>{pageLabels[item.page]()}</span>
									<ArrowRight />
								</Button>
							) : null}
						</div>
					</li>
				))}
			</ul>
			{items.length > MAX_ATTENTION_ITEMS ? (
				<p className="text-muted-foreground border-t px-4 py-2 text-xs">
					{m.diagnosticsAttentionMore({ count: items.length - MAX_ATTENTION_ITEMS })}
				</p>
			) : null}
		</Card>
	);
}

export function QuietConfigNotes({ data }: { data: AdminDiagnostics }) {
	const notes: { key: string; envVar: string; text: string }[] = [];
	if (!data.config.proxyHeaderDetected && data.config.trustedProxiesCount === 0) {
		notes.push({
			key: "trusted-proxies",
			envVar: "TRUSTED_PROXIES",
			text: m.diagnosticsQuietTrustedProxies(),
		});
	}
	if (data.config.allowedIpsCount === 0) {
		notes.push({
			key: "allowed-ips",
			envVar: "ALLOWED_IPS",
			text: m.diagnosticsQuietAllowedIps(),
		});
	}
	if (notes.length === 0) {
		return null;
	}
	return (
		<div className="flex flex-col gap-1">
			{notes.map((note) => (
				<p key={note.key} className="text-muted-foreground flex items-start gap-1.5 text-xs">
					<Info className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
					<span>
						<Mono>{note.envVar}</Mono> {note.text}
					</span>
				</p>
			))}
		</div>
	);
}

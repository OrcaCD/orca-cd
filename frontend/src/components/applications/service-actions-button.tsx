import { useState } from "react";
import { ChevronDown, Loader2Icon, Play, Power, RotateCw, Square } from "lucide-react";
import { ContainerStatePill } from "@/components/applications/monitoring/container-state";
import {
	ResponsiveDialog,
	ResponsiveDialogContent,
	ResponsiveDialogDescription,
	ResponsiveDialogFooter,
	ResponsiveDialogHeader,
	ResponsiveDialogTitle,
} from "@/components/responsive-dialog";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
	DropdownMenu,
	DropdownMenuContent,
	DropdownMenuItem,
	DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
	Table,
	TableBody,
	TableCell,
	TableHead,
	TableHeader,
	TableRow,
} from "@/components/ui/table";
import { toast } from "@/components/ui/toast";
import { AgentStatus } from "@/lib/agents";
import {
	type ContainerInfo,
	refreshApplicationContainers,
	revalidateApplicationContainers,
} from "@/lib/application-containers";
import { runServiceAction, type Application, type ServiceAction } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import { toggled } from "@/lib/utils";
import { toastError } from "@/components/toast-error";

const serviceActions = {
	start: {
		icon: Play,
		label: () => m.serviceActionStart(),
		description: () => m.serviceActionStartDescription(),
		running: () => m.serviceActionStarting(),
		done: () => m.serviceActionStarted(),
		dialogTitle: () => m.serviceActionStartTitle(),
		dialogDescription: () => m.serviceActionStartDialogDescription(),
	},
	restart: {
		icon: RotateCw,
		label: () => m.serviceActionRestart(),
		description: () => m.serviceActionRestartDescription(),
		running: () => m.serviceActionRestarting(),
		done: () => m.serviceActionRestarted(),
		dialogTitle: () => m.serviceActionRestartTitle(),
		dialogDescription: () => m.serviceActionRestartDialogDescription(),
	},
	stop: {
		icon: Square,
		label: () => m.serviceActionStop(),
		description: () => m.serviceActionStopDescription(),
		running: () => m.serviceActionStopping(),
		done: () => m.serviceActionStopped(),
		dialogTitle: () => m.serviceActionStopTitle(),
		dialogDescription: () => m.serviceActionStopDialogDescription(),
	},
} satisfies Record<ServiceAction, unknown>;

const actionOrder: ServiceAction[] = ["start", "restart", "stop"];

/**
 * One container per service, whose state stands for the service in the dialog. A stopped
 * replica of a scaled service takes precedence, as it is the reason to start or restart it.
 */
function representativeContainers(containers: ContainerInfo[]): ContainerInfo[] {
	const byService = new Map<string, ContainerInfo>();
	for (const container of containers) {
		const current = byService.get(container.service);
		if (!current || (current.state === "running" && container.state !== "running")) {
			byService.set(container.service, container);
		}
	}
	return [...byService.values()];
}

export function ServiceActionsButton({ application }: { application: Application }) {
	const [loading, setLoading] = useState(false);
	const [running, setRunning] = useState<ServiceAction | null>(null);
	const [choice, setChoice] = useState<{
		action: ServiceAction;
		services: ContainerInfo[];
	} | null>(null);
	const [selected, setSelected] = useState<string[]>([]);
	const [dialogOpen, setDialogOpen] = useState(false);

	const agentOffline = application.agentStatus === AgentStatus.Offline;

	async function run(action: ServiceAction, services: string[]) {
		setRunning(action);
		try {
			await runServiceAction(application.id, action, services);
			toast.add({ type: "success", title: serviceActions[action].done() });
		} catch (err) {
			toastError(err, m.serviceActionFailed());
		} finally {
			setRunning(null);
		}
		void revalidateApplicationContainers(application.id);
	}

	async function handleAction(action: ServiceAction) {
		setLoading(true);
		let services: ContainerInfo[];
		try {
			services = representativeContainers(await refreshApplicationContainers(application.id));
		} catch (err) {
			toastError(err, m.serviceActionFailed());
			return;
		} finally {
			setLoading(false);
		}

		if (services.length === 0) {
			toast.add({ type: "error", title: m.serviceActionNoContainers() });
			return;
		}
		if (services.length === 1) {
			await run(action, [services[0].service]);
			return;
		}
		setSelected([]);
		setChoice({ action, services });
		setDialogOpen(true);
	}

	function handleConfirm() {
		if (!choice) {
			return;
		}
		const services = choice.services
			.map((container) => container.service)
			.filter((service) => selected.includes(service));
		setDialogOpen(false);
		void run(choice.action, services);
	}

	const busy = loading || running !== null;
	const serviceCount = choice?.services.length ?? 0;

	return (
		<>
			<DropdownMenu>
				<DropdownMenuTrigger
					render={
						<Button
							variant="outline"
							disabled={busy || agentOffline}
							title={agentOffline ? m.serviceActionsAgentOffline() : undefined}
						/>
					}
				>
					{busy ? <Loader2Icon className="motion-safe:animate-spin" /> : <Power />}
					{running ? serviceActions[running].running() : m.serviceActions()}
					<ChevronDown />
				</DropdownMenuTrigger>
				<DropdownMenuContent align="end" className="w-72">
					{actionOrder.map((action) => {
						const { icon: Icon, label, description } = serviceActions[action];
						return (
							<DropdownMenuItem
								key={action}
								onClick={() => void handleAction(action)}
								className="items-start cursor-pointer"
							>
								<Icon className="mt-0.5 h-4 w-4" />
								<div className="flex flex-col gap-0.5">
									<span>{label()}</span>
									<span className="text-xs text-muted-foreground">{description()}</span>
								</div>
							</DropdownMenuItem>
						);
					})}
				</DropdownMenuContent>
			</DropdownMenu>

			<ResponsiveDialog open={dialogOpen} onOpenChange={setDialogOpen}>
				<ResponsiveDialogContent className="sm:max-w-lg">
					{choice && (
						<>
							<ResponsiveDialogHeader>
								<ResponsiveDialogTitle>
									{serviceActions[choice.action].dialogTitle()}
								</ResponsiveDialogTitle>
								<ResponsiveDialogDescription>
									{serviceActions[choice.action].dialogDescription()}
								</ResponsiveDialogDescription>
							</ResponsiveDialogHeader>

							<div className="max-h-[50vh] overflow-auto rounded-xl border bg-card">
								<Table>
									<TableHeader>
										<TableRow>
											<TableHead className="w-8 [&:has([role=checkbox])]:pr-1">
												<Checkbox
													aria-label={m.serviceActionSelectAll()}
													checked={selected.length === serviceCount}
													indeterminate={selected.length > 0 && selected.length < serviceCount}
													onCheckedChange={(checked) =>
														setSelected(
															checked ? choice.services.map((container) => container.service) : [],
														)
													}
												/>
											</TableHead>
											<TableHead>{m.serviceActionColumnService()}</TableHead>
											<TableHead>{m.serviceActionColumnState()}</TableHead>
										</TableRow>
									</TableHeader>
									<TableBody>
										{choice.services.map((container) => (
											<TableRow key={container.service}>
												<TableCell className="[&:has([role=checkbox])]:pr-1">
													<Checkbox
														aria-label={m.serviceActionSelectService({
															service: container.service,
														})}
														checked={selected.includes(container.service)}
														onCheckedChange={() =>
															setSelected((current) => toggled(current, container.service))
														}
													/>
												</TableCell>
												<TableCell className="font-mono">{container.service}</TableCell>
												<TableCell>
													<ContainerStatePill container={container} />
												</TableCell>
											</TableRow>
										))}
									</TableBody>
								</Table>
							</div>

							<ResponsiveDialogFooter>
								<Button type="button" variant="outline" onClick={() => setDialogOpen(false)}>
									{m.cancel()}
								</Button>
								<Button
									type="button"
									variant={choice.action === "stop" ? "destructive" : "default"}
									disabled={selected.length === 0}
									onClick={handleConfirm}
								>
									{serviceActions[choice.action].label()}
								</Button>
							</ResponsiveDialogFooter>
						</>
					)}
				</ResponsiveDialogContent>
			</ResponsiveDialog>
		</>
	);
}

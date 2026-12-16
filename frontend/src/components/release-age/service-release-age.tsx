import { Info, RotateCcw } from "lucide-react";
import { useRef, useState } from "react";
import { InfoTooltip, InfoTooltipContent, InfoTooltipTrigger } from "@/components/info-tooltip";
import { Button } from "@/components/ui/button";
import { ButtonGroup } from "@/components/ui/button-group";
import { Input } from "@/components/ui/input";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { toast } from "@/components/ui/toast";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { updateServiceReleaseAge, type Application } from "@/lib/applications";
import { m } from "@/lib/paraglide/messages";
import {
	formatReleaseAge,
	maxReleaseAgeSeconds,
	unitFor,
	unitSeconds,
	type ReleaseAgeUnit,
} from "@/lib/release-age";
import { cn } from "@/lib/utils";

function amountIn(seconds: number, unit: ReleaseAgeUnit): string {
	return String(Number((seconds / unitSeconds[unit]).toFixed(4)));
}

function useSaveServiceReleaseAge(
	applicationId: string,
	service: string,
	onUpdated: (application: Application) => Promise<unknown>,
) {
	const [saving, setSaving] = useState(false);

	async function save(seconds: number | null): Promise<boolean> {
		setSaving(true);
		try {
			await onUpdated(await updateServiceReleaseAge(applicationId, service, seconds));
			toast.add({
				type: "success",
				title: m.releaseAgeServiceUpdated(),
				description: m.releaseAgeAppliesNextCheck(),
			});
			return true;
		} catch (err) {
			toast.add({
				type: "error",
				title: err instanceof Error ? err.message : m.failedSaveApplication(),
			});
			return false;
		} finally {
			setSaving(false);
		}
	}

	return { saving, save };
}

// ServiceReleaseAgeSwitch turns waiting for the minimum release age of a
// service off, which only admins can. It is meant for images the users build
// themselves, which the hub can't tell apart from others.
export function ServiceReleaseAgeSwitch({
	applicationId,
	service,
	override,
	isAdmin,
	disabled,
	onUpdated,
}: {
	applicationId: string;
	service: string;
	override: number | undefined;
	isAdmin: boolean;
	disabled: boolean;
	onUpdated: (application: Application) => Promise<unknown>;
}) {
	const { saving, save } = useSaveServiceReleaseAge(applicationId, service, onUpdated);
	const off = override === 0;

	return (
		<Switch
			checked={!off}
			// Turning it on again only raises the age, which needs no admin.
			disabled={saving || disabled || (!off && !isAdmin)}
			aria-label={m.releaseAgeServiceWait({ service })}
			title={isAdmin || off ? undefined : m.releaseAgeOffAdminOnly()}
			onCheckedChange={(checked) => void save(checked ? null : 0)}
		/>
	);
}

// ServiceReleaseAge edits the minimum release age of a service in place.
// An empty age uses the default of the application. Only admins can set it
// below the global minimum.
export function ServiceReleaseAge({
	applicationId,
	service,
	override,
	appAge,
	globalAge,
	isAdmin,
	disabled,
	onUpdated,
}: {
	applicationId: string;
	service: string;
	override: number | undefined;
	appAge: number;
	globalAge: number;
	isAdmin: boolean;
	disabled: boolean;
	onUpdated: (application: Application) => Promise<unknown>;
}) {
	const [unit, setUnit] = useState<ReleaseAgeUnit>(() => unitFor(override ?? appAge));
	// The age typed in but not saved yet, null while it shows the saved one.
	const [draft, setDraft] = useState<string | null>(null);
	const unitMenuRef = useRef<HTMLDivElement>(null);
	const { saving, save: saveSeconds } = useSaveServiceReleaseAge(applicationId, service, onUpdated);

	const off = override === 0;
	const text = draft ?? (override === undefined || off ? "" : amountIn(override, unit));
	const error = draft === null ? undefined : validate(draft, unit);

	function validate(value: string, valueUnit: ReleaseAgeUnit): string | undefined {
		if (value.trim() === "") {
			return undefined;
		}
		const seconds = Number(value) * unitSeconds[valueUnit];
		if (Number.isNaN(seconds) || seconds < 0 || seconds > maxReleaseAgeSeconds) {
			return m.validationReleaseAgeRange();
		}
		if (isAdmin) {
			return undefined;
		}
		if (seconds < globalAge) {
			return m.releaseAgeAtLeastGlobal({ age: formatReleaseAge(globalAge) });
		}
		if (seconds === 0) {
			return m.releaseAgeOffAdminOnly();
		}
		return undefined;
	}

	async function save(value: string, valueUnit: ReleaseAgeUnit) {
		if (validate(value, valueUnit)) {
			return;
		}
		const seconds = value.trim() === "" ? null : Math.round(Number(value) * unitSeconds[valueUnit]);
		if (seconds === (override ?? null)) {
			setDraft(null);
			return;
		}
		if (await saveSeconds(seconds)) {
			setDraft(null);
		}
	}

	return (
		<div className="flex items-center gap-1">
			{/* An error stays open while the age is invalid, as there is no other place showing it. */}
			<Tooltip open={error !== undefined}>
				<TooltipTrigger render={<div />}>
					<ButtonGroup
						onBlur={(e) => {
							// Focus moving to the unit, or into its menu that renders in a portal, is
							// not leaving: picking a unit right after typing saves the age once, in that unit.
							const next = e.relatedTarget;
							if (next && (e.currentTarget.contains(next) || unitMenuRef.current?.contains(next))) {
								return;
							}
							if (draft !== null) {
								void save(draft, unit);
							}
						}}
					>
						<Input
							type="number"
							min={0}
							step="any"
							className="w-16 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
							placeholder={off ? "" : amountIn(appAge, unit)}
							value={text}
							disabled={saving || disabled || off}
							aria-invalid={error !== undefined}
							aria-label={m.releaseAgeServiceLabel({ service })}
							onChange={(e) => setDraft(e.target.value)}
							onKeyDown={(e) => {
								// Leaving the group saves the age.
								if (e.key === "Enter") {
									e.currentTarget.blur();
								}
								if (e.key === "Escape") {
									setDraft(null);
								}
							}}
						/>
						<Select
							items={[
								{ value: "hours", label: m.releaseAgeUnitHours() },
								{ value: "days", label: m.releaseAgeUnitDays() },
							]}
							value={unit}
							disabled={saving || disabled || off}
							onValueChange={(value: ReleaseAgeUnit | null) => {
								if (!value) {
									return;
								}
								setUnit(value);
								// Without a draft the saved age is only shown in the other unit.
								if (draft !== null) {
									void save(draft, value);
								}
							}}
						>
							<SelectTrigger className="w-24" aria-label={m.releaseAgeUnit()}>
								<SelectValue />
							</SelectTrigger>
							<SelectContent ref={unitMenuRef}>
								<SelectItem value="hours">{m.releaseAgeUnitHours()}</SelectItem>
								<SelectItem value="days">{m.releaseAgeUnitDays()}</SelectItem>
							</SelectContent>
						</Select>
					</ButtonGroup>
				</TooltipTrigger>
				<TooltipContent>{error}</TooltipContent>
			</Tooltip>
			<InfoTooltip>
				<InfoTooltipTrigger
					className="text-muted-foreground cursor-help"
					aria-label={m.releaseAgeServiceHintFor({ service })}
				>
					<Info className="size-4" />
				</InfoTooltipTrigger>
				<InfoTooltipContent>
					{off
						? m.releaseAgeServiceOff()
						: m.releaseAgeDefaultHint({ age: formatReleaseAge(appAge) })}
				</InfoTooltipContent>
			</InfoTooltip>
			<Button
				variant="ghost"
				size="icon-xs"
				className={cn((override === undefined || off) && "invisible")}
				aria-label={m.releaseAgeUseDefaultFor({ service })}
				title={m.releaseAgeUseDefaultFor({ service })}
				disabled={saving || disabled}
				onClick={() => void save("", unit)}
			>
				<RotateCcw />
			</Button>
		</div>
	);
}

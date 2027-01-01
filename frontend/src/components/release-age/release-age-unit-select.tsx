import type { Ref } from "react";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { m } from "@/lib/paraglide/messages";
import type { ReleaseAgeUnit } from "@/lib/release-age";

export function ReleaseAgeUnitSelect({
	value,
	onChange,
	disabled,
	className,
	menuRef,
}: {
	value: ReleaseAgeUnit;
	onChange: (unit: ReleaseAgeUnit) => void;
	disabled?: boolean;
	className: string;
	menuRef?: Ref<HTMLDivElement>;
}) {
	const units: { value: ReleaseAgeUnit; label: string }[] = [
		{ value: "hours", label: m.releaseAgeUnitHours() },
		{ value: "days", label: m.releaseAgeUnitDays() },
	];
	return (
		<Select
			items={units}
			value={value}
			disabled={disabled}
			onValueChange={(unit: ReleaseAgeUnit | null) => {
				if (unit) {
					onChange(unit);
				}
			}}
		>
			<SelectTrigger className={className} aria-label={m.releaseAgeUnit()}>
				<SelectValue />
			</SelectTrigger>
			<SelectContent ref={menuRef}>
				{units.map((unit) => (
					<SelectItem key={unit.value} value={unit.value}>
						{unit.label}
					</SelectItem>
				))}
			</SelectContent>
		</Select>
	);
}

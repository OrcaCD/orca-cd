import { useState } from "react";
import { ButtonGroup } from "@/components/ui/button-group";
import { Input } from "@/components/ui/input";
import { amountIn, unitFor, unitSeconds, type ReleaseAgeUnit as Unit } from "@/lib/release-age";
import { ReleaseAgeUnitSelect } from "@/components/release-age/release-age-unit-select";

export function ReleaseAgeInput({
	id,
	seconds,
	onChange,
	onBlur,
	invalid,
}: {
	id: string;
	seconds: number;
	onChange: (seconds: number) => void;
	onBlur: () => void;
	invalid: boolean;
}) {
	// The unit picked for the age this input set. When the age changes from
	// outside, e.g. on Cancel or a change by someone else, the unit follows it.
	const [picked, setPicked] = useState<{ unit: Unit; seconds: number }>(() => ({
		unit: unitFor(seconds),
		seconds,
	}));
	const unit = picked.seconds === seconds ? picked.unit : unitFor(seconds);
	const amount = amountIn(seconds, unit);

	function change(value: number, newUnit: Unit) {
		const newSeconds = Math.round(value * unitSeconds[newUnit]);
		setPicked({ unit: newUnit, seconds: newSeconds });
		onChange(newSeconds);
	}

	return (
		<ButtonGroup>
			<Input
				id={id}
				type="number"
				min={0}
				step="any"
				className="w-28 [appearance:textfield] [&::-webkit-inner-spin-button]:appearance-none [&::-webkit-outer-spin-button]:appearance-none"
				value={amount}
				aria-invalid={invalid}
				onBlur={onBlur}
				onChange={(e) => change(Number(e.target.value), unit)}
			/>
			<ReleaseAgeUnitSelect
				value={unit}
				onChange={(newUnit) => change(amount, newUnit)}
				className="w-32"
			/>
		</ButtonGroup>
	);
}

import { useId } from "react";
import { type FormField } from "@/components/form-fields";
import { LabelWithInfo } from "@/components/info-tooltip";
import { Switch } from "@/components/ui/switch";

export function SwitchRow({
	label,
	description,
	checked,
	onCheckedChange,
}: {
	label: string;
	description: string;
	checked: boolean;
	onCheckedChange: (checked: boolean) => void;
}) {
	const labelId = useId();
	return (
		<div className="flex items-center justify-between gap-4 rounded-md border p-3">
			<div>
				<p id={labelId} className="text-sm font-medium">
					{label}
				</p>
				<p className="text-xs text-muted-foreground">{description}</p>
			</div>
			<Switch aria-labelledby={labelId} checked={checked} onCheckedChange={onCheckedChange} />
		</div>
	);
}

/** A setting with its switch at the end of the row and an explanation in a tooltip. */
export function SwitchFieldRow({
	field,
	label,
	info,
	disabled,
}: {
	field: FormField<boolean>;
	label: string;
	info: string;
	disabled: boolean;
}) {
	return (
		<div className="flex items-center justify-between gap-4">
			<LabelWithInfo htmlFor={field.name} info={info} className="cursor-pointer">
				{label}
			</LabelWithInfo>
			<Switch
				id={field.name}
				checked={field.state.value}
				onCheckedChange={field.handleChange}
				disabled={disabled}
			/>
		</div>
	);
}

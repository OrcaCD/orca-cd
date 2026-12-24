import type { ComponentProps, ReactNode } from "react";
import { Checkbox } from "@/components/ui/checkbox";
import { Field, FieldContent, FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
	Select,
	SelectContent,
	SelectItem,
	SelectTrigger,
	SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { m } from "@/lib/paraglide/messages";

/** The part of a TanStack Form field that the inputs need. */
export interface FormField<T> {
	name: string;
	state: {
		value: T;
		meta: {
			isTouched: boolean;
			isValid: boolean;
			errors: ComponentProps<typeof FieldError>["errors"];
		};
	};
	handleBlur: () => void;
	handleChange: (value: T) => void;
}

interface FieldTexts {
	label: ReactNode;
	hint?: ReactNode;
	/** Shown below the hint, such as why the field can't be changed. */
	note?: ReactNode;
}

/** The wizards validate steps the user has not seen yet, whose errors are kept back until then. */
export function isFieldInvalid(field: Pick<FormField<unknown>, "state">): boolean {
	return field.state.meta.isTouched && !field.state.meta.isValid;
}

type InputProps = Omit<
	ComponentProps<typeof Input>,
	"id" | "name" | "value" | "onBlur" | "onChange"
>;

function InputField<T extends string | number>({
	field,
	parse,
	label,
	hint,
	note,
	...inputProps
}: { field: FormField<T>; parse: (value: string) => T } & FieldTexts & InputProps) {
	const isInvalid = isFieldInvalid(field);
	return (
		<Field data-invalid={isInvalid}>
			<Label htmlFor={field.name}>{label}</Label>
			<Input
				id={field.name}
				name={field.name}
				value={field.state.value}
				onBlur={field.handleBlur}
				onChange={(e) => field.handleChange(parse(e.target.value))}
				aria-invalid={isInvalid}
				{...inputProps}
			/>
			{hint && <p className="text-xs text-muted-foreground">{hint}</p>}
			{note}
			{isInvalid && <FieldError errors={field.state.meta.errors} />}
		</Field>
	);
}

export function TextField(props: { field: FormField<string> } & FieldTexts & InputProps) {
	return <InputField parse={String} {...props} />;
}

export function NumberField(
	props: { field: FormField<number> } & FieldTexts & Omit<InputProps, "type">,
) {
	return <InputField parse={Number} type="number" {...props} />;
}

interface ToggleFieldProps extends FieldTexts {
	field: FormField<boolean>;
	disabled?: boolean;
}

function ToggleField({
	field,
	label,
	hint,
	note,
	control,
}: Omit<ToggleFieldProps, "disabled"> & { control: ReactNode }) {
	const isInvalid = isFieldInvalid(field);
	return (
		<Field data-invalid={isInvalid}>
			<div className="flex items-start gap-3">
				{control}
				<div className="space-y-1">
					<Label htmlFor={field.name}>{label}</Label>
					{hint && <p className="text-xs text-muted-foreground">{hint}</p>}
					{note}
				</div>
			</div>
			{isInvalid && <FieldError errors={field.state.meta.errors} />}
		</Field>
	);
}

export function CheckboxField({ disabled, ...props }: ToggleFieldProps) {
	const { field } = props;
	return (
		<ToggleField
			{...props}
			control={
				<Checkbox
					id={field.name}
					checked={field.state.value}
					onCheckedChange={field.handleChange}
					disabled={disabled}
				/>
			}
		/>
	);
}

export function SwitchField({ disabled, ...props }: ToggleFieldProps) {
	const { field } = props;
	return (
		<ToggleField
			{...props}
			control={
				<Switch
					id={field.name}
					checked={field.state.value}
					onCheckedChange={field.handleChange}
					disabled={disabled}
				/>
			}
		/>
	);
}

export function SelectField({
	field,
	id,
	label,
	placeholder,
	options,
	isLoading = false,
	loadingText = m.loadingDots(),
	disabled,
	inline = false,
}: {
	field: FormField<string>;
	id: string;
	label: string;
	placeholder: string;
	options: { label: string; value: string }[];
	isLoading?: boolean;
	loadingText?: string;
	disabled?: boolean;
	/** Places the label next to the select where there is room. */
	inline?: boolean;
}) {
	const isInvalid = isFieldInvalid(field);
	const error = isInvalid && <FieldError errors={field.state.meta.errors} />;
	return (
		<Field orientation={inline ? "responsive" : "vertical"} data-invalid={isInvalid}>
			{inline ? (
				<FieldContent>
					<Label htmlFor={id}>{label}</Label>
					{error}
				</FieldContent>
			) : (
				<Label htmlFor={id}>{label}</Label>
			)}
			<Select
				name={field.name}
				value={field.state.value}
				onValueChange={(value) => field.handleChange(value ?? "")}
				disabled={disabled}
				items={options}
			>
				<SelectTrigger id={id} aria-invalid={isInvalid} className={inline ? "min-w-30" : "w-full"}>
					<SelectValue placeholder={placeholder} />
				</SelectTrigger>
				<SelectContent alignItemWithTrigger={!inline}>
					{isLoading ? (
						<div className="p-2">{loadingText}</div>
					) : (
						options.map((option) => (
							<SelectItem key={option.value} value={option.value}>
								{option.label}
							</SelectItem>
						))
					)}
				</SelectContent>
			</Select>
			{!inline && error}
		</Field>
	);
}

/** Options for things that are chosen by name and stored by ID. */
export function toOptions(items: { id: string; name: string }[] | undefined) {
	return items?.map((item) => ({ label: item.name, value: item.id })) ?? [];
}

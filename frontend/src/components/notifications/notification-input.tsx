import type { ComponentProps } from "react";
import { Field, FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { m } from "@/lib/paraglide/messages";

export type NotificationFieldBinding = {
	name: string;
	state: {
		value: string;
		meta: {
			isTouched: boolean;
			isValid: boolean;
			errors: unknown[];
		};
	};
	handleBlur: () => void;
	handleChange: (value: string) => void;
};

export type FieldErrorList = Array<{ message?: string } | undefined>;

type NotificationInputProps = Pick<
	ComponentProps<"input">,
	"type" | "inputMode" | "min" | "max" | "step" | "placeholder"
> & {
	field: NotificationFieldBinding;
	label: string;
	optional?: boolean;
};

export function NotificationInput({ field, label, optional, ...props }: NotificationInputProps) {
	const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;

	return (
		<Field data-invalid={isInvalid}>
			<Label htmlFor={field.name}>
				{label}
				{optional && ` ${m.optional()}`}
			</Label>
			<Input
				{...props}
				id={field.name}
				value={field.state.value}
				onBlur={field.handleBlur}
				onChange={(event) => field.handleChange(event.target.value)}
			/>
			{isInvalid && <FieldError errors={field.state.meta.errors as FieldErrorList} />}
		</Field>
	);
}

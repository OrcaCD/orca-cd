import type { ReactNode } from "react";
import { type FormField, isFieldInvalid } from "@/components/form-fields";
import { LabelWithInfo } from "@/components/info-tooltip";
import { Field, FieldDescription, FieldError, FieldLabel } from "@/components/ui/field";
import { Textarea } from "@/components/ui/textarea";
import { m } from "@/lib/paraglide/messages";

export function AllowedIpsField({
	field,
	compact = false,
	disabled,
	children,
}: {
	field: FormField<string>;
	/** Explains the field in a tooltip instead of below it. */
	compact?: boolean;
	disabled?: boolean;
	children?: ReactNode;
}) {
	const isInvalid = isFieldInvalid(field);
	const label = `${m.agentAllowedIps()} ${m.optional()}`;
	return (
		<Field data-invalid={isInvalid}>
			{compact ? (
				<LabelWithInfo htmlFor={field.name} info={m.agentAllowedIpsTooltip()}>
					{label}
				</LabelWithInfo>
			) : (
				<FieldLabel htmlFor={field.name}>{label}</FieldLabel>
			)}
			<Textarea
				id={field.name}
				value={field.state.value}
				onBlur={field.handleBlur}
				onChange={(e) => field.handleChange(e.target.value)}
				placeholder={m.agentAllowedIpsPlaceholder()}
				className="min-h-24 font-mono text-sm"
				aria-invalid={isInvalid}
				disabled={disabled}
			/>
			{!compact && <FieldDescription>{m.agentAllowedIpsTooltip()}</FieldDescription>}
			{children}
			{isInvalid && <FieldError errors={field.state.meta.errors} />}
		</Field>
	);
}

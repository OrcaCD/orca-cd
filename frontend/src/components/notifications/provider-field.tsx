import type { ComponentProps } from "react";
import { DocsLink } from "@/components/docs-link";
import { SwitchRow } from "@/components/switch-row";
import { Field, FieldError } from "@/components/ui/field";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { m } from "@/lib/paraglide/messages";
import type { ProviderValues } from "./providers";
import type { ProviderField } from "./providers/provider";

export function ProviderFieldInput({
	config,
	value,
	onChange,
	onBlur,
	errors,
}: {
	config: ProviderField<ProviderValues>;
	value: string | boolean;
	onChange: (value: string | boolean) => void;
	onBlur: () => void;
	errors: ComponentProps<typeof FieldError>["errors"];
}) {
	const { name, docs, textareaClass } = config;
	if (typeof value === "boolean") {
		return (
			<SwitchRow
				label={config.label()}
				description={config.description?.() ?? ""}
				checked={value}
				onCheckedChange={onChange}
			/>
		);
	}

	const isInvalid = Boolean(errors?.length);
	const inputProps = {
		id: name,
		value,
		onBlur,
		onChange: (event: { target: { value: string } }) => onChange(event.target.value),
		placeholder: config.placeholder?.(),
		"aria-invalid": isInvalid,
	};
	return (
		<Field data-invalid={isInvalid}>
			<div className="flex items-center justify-between gap-3">
				<Label htmlFor={name}>
					{config.label()}
					{!config.required && ` ${m.optional()}`}
				</Label>
				{docs && <DocsLink href={docs.url}>{docs.label()}</DocsLink>}
			</div>
			{textareaClass ? (
				<Textarea {...inputProps} className={textareaClass} />
			) : (
				<Input {...inputProps} {...config.input} />
			)}
			{isInvalid && <FieldError errors={errors} />}
		</Field>
	);
}

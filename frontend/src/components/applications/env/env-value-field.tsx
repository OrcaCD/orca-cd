import { Field, FieldError, FieldLabel } from "@/components/ui/field";
import { Textarea } from "@/components/ui/textarea";
import { envValueErrorMessage, validateEnvValue } from "@/lib/application-env";
import { m } from "@/lib/paraglide/messages";

/** An empty value is only an error once the user tried to submit it. */
export function envValueMessage(value: string, submitted: boolean): string | null {
	const error = validateEnvValue(value);
	if (error) {
		return envValueErrorMessage(error);
	}
	return submitted && value === "" ? m.envErrorValueEmpty() : null;
}

export function EnvValueField({
	id,
	value,
	onChange,
	message,
}: {
	id: string;
	value: string;
	onChange: (value: string) => void;
	message: string | null;
}) {
	return (
		<Field data-invalid={message !== null}>
			<FieldLabel htmlFor={id}>{m.envValueLabel()}</FieldLabel>
			<Textarea
				id={id}
				className="min-h-9 resize-none font-mono"
				rows={1}
				value={value}
				onChange={(e) => onChange(e.target.value)}
				autoComplete="off"
				spellCheck={false}
				aria-invalid={message !== null}
			/>
			{message && <FieldError>{message}</FieldError>}
		</Field>
	);
}

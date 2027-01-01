import { Field, FieldError } from "@/components/ui/field";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { m } from "@/lib/paraglide/messages";
import type { NotificationFieldBinding, FieldErrorList } from "./notification-input";

export function WebhookHeadersField({ field }: { field: NotificationFieldBinding }) {
	const isInvalid = field.state.meta.isTouched && !field.state.meta.isValid;

	return (
		<Field data-invalid={isInvalid}>
			<Label htmlFor={field.name}>
				{m.headers()} {m.optional()}
			</Label>
			<Textarea
				id={field.name}
				value={field.state.value}
				onBlur={field.handleBlur}
				onChange={(event) => field.handleChange(event.target.value)}
				placeholder={m.notificationWebhookHeadersPlaceholder()}
				className="min-h-24 font-mono text-sm"
			/>
			{isInvalid && <FieldError errors={field.state.meta.errors as FieldErrorList} />}
		</Field>
	);
}

type WebhookNotificationConfig = {
	webhookUrl: string;
	headers?: Record<string, string>;
};

type WebhookNotificationBuilderValues = {
	webhookUrl: string;
	webhookHeaders: string;
};

const headerNamePattern = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;

export function parseWebhookHeaders(rawHeaders: string): Record<string, string> | null {
	const headers: Record<string, string> = {};

	for (const line of rawHeaders.split(/\r?\n/)) {
		const trimmedLine = line.trim();
		if (trimmedLine === "") {
			continue;
		}

		const separatorIndex = trimmedLine.indexOf(":");
		if (separatorIndex <= 0) {
			return null;
		}

		const name = trimmedLine.slice(0, separatorIndex).trim();
		if (!headerNamePattern.test(name)) {
			return null;
		}

		headers[name] = trimmedLine.slice(separatorIndex + 1).trim();
	}

	return headers;
}

export function buildWebhookNotificationConfig(
	values: WebhookNotificationBuilderValues,
): string | null {
	const webhookUrl = values.webhookUrl.trim();
	const headers = parseWebhookHeaders(values.webhookHeaders);
	if (!headers) {
		return null;
	}

	const config: WebhookNotificationConfig = { webhookUrl };
	if (Object.keys(headers).length > 0) {
		config.headers = headers;
	}

	return JSON.stringify(config);
}

import { m } from "@/lib/paraglide/messages";
import { defineProvider, isHttpUrl } from "./provider";

const headerNamePattern = /^[!#$%&'*+\-.^_`|~0-9A-Za-z]+$/;

function parseHeaders(value: string): Record<string, string> | null {
	const headers: Record<string, string> = {};
	for (const line of value.split(/\r?\n/)) {
		if (line.trim() === "") {
			continue;
		}
		const separator = line.indexOf(":");
		const name = line.slice(0, separator).trim();
		if (separator === -1 || !headerNamePattern.test(name)) {
			return null;
		}
		headers[name] = line.slice(separator + 1).trim();
	}
	return headers;
}

export const webhook = defineProvider({
	defaults: { webhookUrl: "", webhookHeaders: "" },
	fields: [
		{
			name: "webhookUrl",
			label: () => m.webhookUrl(),
			placeholder: () => m.notificationGenericWebhookUrlPlaceholder(),
			input: { type: "url" },
			required: () => m.validationNotificationWebhookUrlRequired(),
			validate: (value) =>
				isHttpUrl(value) ? undefined : m.validationNotificationGenericWebhookUrlInvalid(),
		},
		{
			name: "webhookHeaders",
			label: () => m.headers(),
			placeholder: () => m.notificationWebhookHeadersPlaceholder(),
			textareaClass: "min-h-24 font-mono text-sm",
			validate: (value) =>
				parseHeaders(value) ? undefined : m.validationNotificationWebhookHeadersInvalid(),
		},
	],
	buildConfig: (values) =>
		JSON.stringify({
			webhookUrl: values.webhookUrl.trim(),
			headers: parseHeaders(values.webhookHeaders) ?? undefined,
		}),
});

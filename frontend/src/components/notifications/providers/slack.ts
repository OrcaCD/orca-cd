import { m } from "@/lib/paraglide/messages";
import { defineProvider, parseUrl } from "./provider";

function isWebhookUrl(value: string): boolean {
	const url = parseUrl(value);
	return (
		url?.protocol === "https:" &&
		url.hostname === "hooks.slack.com" &&
		/^\/services(\/+[^/]+){3}\/*$/.test(url.pathname)
	);
}

export const slack = defineProvider({
	defaults: { slackWebhookUrl: "" },
	fields: [
		{
			name: "slackWebhookUrl",
			label: () => m.webhookUrl(),
			placeholder: () => m.notificationSlackWebhookUrlPlaceholder(),
			input: { type: "url" },
			required: () => m.validationNotificationSlackWebhookUrlRequired(),
			validate: (value) =>
				isWebhookUrl(value) ? undefined : m.validationNotificationSlackWebhookUrlInvalid(),
		},
	],
	note: () => m.notificationSlackAppSettingsNote(),
	buildConfig: (values) => JSON.stringify({ webhookUrl: values.slackWebhookUrl.trim() }),
});

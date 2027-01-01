import { m } from "@/lib/paraglide/messages";
import { defineProvider, isHttpUrl, optional, parseUrl } from "./provider";

const discordHostPattern = /(^|\.)discord(?:app)?\.com$/i;

function parseWebhookUrl(value: string) {
	const url = parseUrl(value);
	if (!url || !discordHostPattern.test(url.hostname)) {
		return null;
	}
	const [api, webhooks, webhookId, token] = url.pathname.split("/").filter(Boolean);
	if (api?.toLowerCase() !== "api" || webhooks?.toLowerCase() !== "webhooks" || !token) {
		return null;
	}
	return { token, webhookId, threadId: optional(url.searchParams.get("thread_id") ?? "") };
}

export const discord = defineProvider({
	defaults: {
		discordWebhookUrl: "",
		discordBotName: "",
		discordAvatarUrl: "",
		discordThreadId: "",
	},
	fields: [
		{
			name: "discordWebhookUrl",
			label: () => m.webhookUrl(),
			placeholder: () => m.notificationWebhookUrlPlaceholder(),
			input: { type: "url" },
			required: () => m.validationNotificationWebhookUrlRequired(),
			validate: (value) =>
				parseWebhookUrl(value) ? undefined : m.validationNotificationWebhookUrlInvalid(),
		},
		{
			name: "discordBotName",
			label: () => m.notificationBotName(),
			placeholder: () => m.notificationBotNamePlaceholder(),
		},
		{
			name: "discordAvatarUrl",
			label: () => m.notificationAvatarUrl(),
			placeholder: () => m.notificationAvatarUrlPlaceholder(),
			input: { type: "url" },
			validate: (value) =>
				value === "" || isHttpUrl(value) ? undefined : m.validationNotificationAvatarUrlInvalid(),
		},
		{
			name: "discordThreadId",
			label: () => m.notificationThreadId(),
			placeholder: () => m.notificationThreadIdPlaceholder(),
			input: { inputMode: "numeric" },
			validate: (value) =>
				/^\d*$/.test(value) ? undefined : m.validationNotificationThreadIdInvalid(),
		},
	],
	buildConfig: (values) => {
		const webhook = parseWebhookUrl(values.discordWebhookUrl.trim());
		return JSON.stringify({
			...webhook,
			username: optional(values.discordBotName),
			avatarUrl: optional(values.discordAvatarUrl),
			threadId: optional(values.discordThreadId) ?? webhook?.threadId,
		});
	},
});

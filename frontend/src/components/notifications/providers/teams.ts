import { m } from "@/lib/paraglide/messages";
import { defineProvider, optional, parseUrl } from "./provider";

function isWebhookUrl(value: string): boolean {
	const url = parseUrl(value);
	return url?.protocol === "https:" && url.hash === "";
}

export const teams = defineProvider({
	defaults: { teamsHost: "", teamsTitle: "" },
	fields: [
		{
			name: "teamsHost",
			label: () => m.webhookUrl(),
			placeholder: () => m.notificationTeamsHostPlaceholder(),
			input: { type: "url" },
			required: () => m.validationNotificationTeamsHostRequired(),
			validate: (value) =>
				isWebhookUrl(value) ? undefined : m.validationNotificationTeamsHostInvalid(),
		},
		{
			name: "teamsTitle",
			label: () => m.title(),
			placeholder: () => m.notificationTeamsTitlePlaceholder(),
		},
	],
	buildConfig: (values) =>
		JSON.stringify({ host: values.teamsHost.trim(), title: optional(values.teamsTitle) }),
});

import { m } from "@/lib/paraglide/messages";
import { defineProvider, isHttpUrl, isIntegerBetween, optional } from "./provider";

const appTokenPattern = /^A[-._A-Za-z0-9]{14}$/;

export const gotify = defineProvider({
	defaults: {
		gotifyServerUrl: "",
		gotifyAppToken: "",
		gotifyPriority: "5",
		gotifyCustomPath: "",
	},
	fields: [
		{
			name: "gotifyServerUrl",
			label: () => m.serverUrl(),
			placeholder: () => m.notificationGotifyServerUrlPlaceholder(),
			input: { type: "url" },
			required: () => m.validationNotificationGotifyServerUrlRequired(),
			validate: (value) =>
				isHttpUrl(value) ? undefined : m.validationNotificationGotifyServerUrlInvalid(),
		},
		{
			name: "gotifyAppToken",
			label: () => m.appToken(),
			placeholder: () => m.notificationGotifyAppTokenPlaceholder(),
			input: { type: "password" },
			required: () => m.validationNotificationGotifyAppTokenRequired(),
			validate: (value) =>
				appTokenPattern.test(value) ? undefined : m.validationNotificationGotifyAppTokenInvalid(),
		},
		{
			name: "gotifyPriority",
			label: () => m.priority(),
			placeholder: () => "5",
			input: { type: "number", min: -2, max: 10, step: 1 },
			required: () => m.validationNotificationGotifyPriorityInvalid(),
			validate: (value) =>
				isIntegerBetween(value, -2, 10)
					? undefined
					: m.validationNotificationGotifyPriorityInvalid(),
		},
		{
			name: "gotifyCustomPath",
			label: () => m.customPath(),
			placeholder: () => m.notificationGotifyCustomPathPlaceholder(),
		},
	],
	buildConfig: (values) =>
		JSON.stringify({
			serverUrl: values.gotifyServerUrl.trim(),
			appToken: values.gotifyAppToken.trim(),
			priority: Number(values.gotifyPriority),
			customPath: optional(values.gotifyCustomPath),
		}),
});

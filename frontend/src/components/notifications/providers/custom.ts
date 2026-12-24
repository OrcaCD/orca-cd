import { m } from "@/lib/paraglide/messages";
import { defineProvider, isHttpUrl } from "./provider";

function isShoutrrrUrl(value: string): boolean {
	// Shoutrrr uses the names of services as schemes, like discord:// or gotify://.
	return value.includes("://") && URL.canParse(value) && !isHttpUrl(value);
}

export const custom = defineProvider({
	defaults: { customShoutrrrUrl: "" },
	fields: [
		{
			name: "customShoutrrrUrl",
			label: () => m.shoutrrrUrl(),
			placeholder: () => m.notificationCustomShoutrrrUrlPlaceholder(),
			docs: {
				url: "https://shoutrrr.nickfedor.com/services/overview/",
				label: () => m.shoutrrrDocs(),
			},
			required: () => m.validationNotificationShoutrrrUrlRequired(),
			validate: (value) =>
				isShoutrrrUrl(value) ? undefined : m.validationNotificationShoutrrrUrlInvalid(),
		},
	],
	buildConfig: (values) => values.customShoutrrrUrl.trim(),
});

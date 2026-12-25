import { m } from "@/lib/paraglide/messages";
import { defineProvider, isIntegerBetween, optional, parseUrl } from "./provider";

const emailPattern = /^[^\s@]+@(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$/;

function isEmailAddress(value: string): boolean {
	return value.length <= 254 && value.indexOf("@") <= 64 && emailPattern.test(value);
}

function isHost(value: string): boolean {
	const url = parseUrl(`smtp://${value}`);
	// Any other part of a URL, like a port or path, is not part of the host.
	return url !== null && url.hostname !== "" && url.href === `smtp://${url.hostname}`;
}

function splitAddresses(value: string): string[] {
	return value
		.split(/\r?\n|,/)
		.map((address) => address.trim())
		.filter((address) => address !== "");
}

export const email = defineProvider({
	defaults: {
		emailSMTPHost: "",
		emailSMTPPort: "587",
		emailUsername: "",
		emailPassword: "",
		emailFromAddress: "",
		emailFromName: "",
		emailToAddresses: "",
		emailUseTLS: true,
	},
	fields: [
		{
			name: "emailSMTPHost",
			label: () => m.smtpHost(),
			placeholder: () => m.notificationEmailSMTPHostPlaceholder(),
			required: () => m.validationNotificationEmailSMTPHostRequired(),
			validate: (value) =>
				isHost(value) ? undefined : m.validationNotificationEmailSMTPHostInvalid(),
		},
		{
			name: "emailSMTPPort",
			label: () => m.smtpPort(),
			placeholder: () => "587",
			input: { type: "number", min: 1, max: 65535, step: 1 },
			required: () => m.validationNotificationEmailSMTPPortInvalid(),
			validate: (value) =>
				isIntegerBetween(value, 1, 65535)
					? undefined
					: m.validationNotificationEmailSMTPPortInvalid(),
		},
		{
			name: "emailUsername",
			label: () => m.smtpUsername(),
			placeholder: () => m.notificationEmailUsernamePlaceholder(),
			validate: (value, values) =>
				value === "" && values.emailPassword !== ""
					? m.validationNotificationEmailUsernameRequiredWithPassword()
					: undefined,
		},
		{
			name: "emailPassword",
			label: () => m.password(),
			placeholder: () => m.notificationEmailPasswordPlaceholder(),
			input: { type: "password" },
		},
		{
			name: "emailFromAddress",
			label: () => m.fromAddress(),
			placeholder: () => m.notificationEmailFromAddressPlaceholder(),
			input: { type: "email" },
			required: () => m.validationNotificationEmailFromAddressRequired(),
			validate: (value) =>
				isEmailAddress(value) ? undefined : m.validationNotificationEmailAddressInvalid(),
		},
		{
			name: "emailFromName",
			label: () => m.fromName(),
			placeholder: () => m.notificationEmailFromNamePlaceholder(),
		},
		{
			name: "emailToAddresses",
			label: () => m.toAddresses(),
			placeholder: () => m.notificationEmailToAddressesPlaceholder(),
			textareaClass: "min-h-20",
			required: () => m.validationNotificationEmailToAddressesRequired(),
			validate: (value) => {
				const addresses = splitAddresses(value);
				return addresses.length > 0 && addresses.every(isEmailAddress)
					? undefined
					: m.validationNotificationEmailToAddressesInvalid();
			},
		},
		{
			name: "emailUseTLS",
			label: () => m.useTls(),
			description: () => m.notificationEmailUseTLSDescription(),
		},
	],
	buildConfig: (values) =>
		JSON.stringify({
			smtpHost: values.emailSMTPHost.trim(),
			smtpPort: Number(values.emailSMTPPort),
			username: optional(values.emailUsername),
			password: values.emailPassword || undefined,
			fromAddress: values.emailFromAddress.trim(),
			fromName: optional(values.emailFromName),
			toAddresses: splitAddresses(values.emailToAddresses),
			useTls: values.emailUseTLS,
		}),
});

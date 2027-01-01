import type { NotificationType } from "@/lib/notifications";
import { custom } from "./custom";
import { discord } from "./discord";
import { email } from "./email";
import { gotify } from "./gotify";
import type { NotificationProvider } from "./provider";
import { slack } from "./slack";
import { teams } from "./teams";
import { webhook } from "./webhook";

export const providerDefaults = {
	...discord.defaults,
	...gotify.defaults,
	...slack.defaults,
	...teams.defaults,
	...email.defaults,
	...webhook.defaults,
	...custom.defaults,
};

export type ProviderValues = typeof providerDefaults;

export const notificationProviders: Record<
	NotificationType,
	Omit<NotificationProvider<ProviderValues>, "defaults">
> = { discord, gotify, slack, teams, email, webhook, custom };

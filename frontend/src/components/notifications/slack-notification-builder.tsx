type SlackNotificationConfig = {
	webhookUrl: string;
};

type SlackNotificationBuilderValues = {
	slackWebhookUrl: string;
};

export function isValidSlackWebhookUrl(rawUrl: string): boolean {
	let parsed: URL;
	try {
		parsed = new URL(rawUrl.trim());
	} catch {
		return false;
	}

	if (parsed.protocol !== "https:") {
		return false;
	}

	if (parsed.hostname.toLowerCase() !== "hooks.slack.com") {
		return false;
	}

	if (!parsed.pathname.startsWith("/services/")) {
		return false;
	}

	const parts = parsed.pathname
		.slice("/services/".length)
		.replace(/\/$/, "")
		.split("/")
		.filter(Boolean);
	return parts.length === 3;
}

export function buildSlackNotificationConfig(
	values: SlackNotificationBuilderValues,
): string | null {
	const webhookUrl = values.slackWebhookUrl.trim();
	if (!isValidSlackWebhookUrl(webhookUrl)) {
		return null;
	}

	return JSON.stringify({ webhookUrl } satisfies SlackNotificationConfig);
}

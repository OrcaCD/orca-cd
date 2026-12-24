type DiscordNotificationConfig = {
	token: string;
	webhookId: string;
	threadId?: string;
	username?: string;
	avatarUrl?: string;
};

type DiscordWebhookUrlParts = {
	token: string;
	webhookId: string;
	threadId?: string;
};

type DiscordNotificationBuilderValues = {
	discordWebhookUrl: string;
	discordBotName: string;
	discordAvatarUrl: string;
	discordThreadId: string;
};

const discordHostPattern = /(^|\.)discord(?:app)?\.com$/i;

function normalizeString(value: unknown): string {
	return typeof value === "string" ? value.trim() : "";
}

export function parseDiscordWebhookUrl(rawWebhookUrl: string): DiscordWebhookUrlParts | null {
	let parsedUrl: URL;
	try {
		parsedUrl = new URL(rawWebhookUrl.trim());
	} catch {
		return null;
	}

	if (!discordHostPattern.test(parsedUrl.hostname)) {
		return null;
	}

	const pathParts = parsedUrl.pathname.split("/").filter(Boolean);
	if (
		pathParts.length < 4 ||
		pathParts[0]?.toLowerCase() !== "api" ||
		pathParts[1]?.toLowerCase() !== "webhooks"
	) {
		return null;
	}

	const webhookId = pathParts[2]?.trim() ?? "";
	const token = pathParts[3]?.trim() ?? "";
	if (webhookId === "" || token === "") {
		return null;
	}

	const threadId = parsedUrl.searchParams.get("thread_id")?.trim() ?? "";

	return {
		token,
		webhookId,
		threadId: threadId === "" ? undefined : threadId,
	};
}

export function buildDiscordNotificationConfig(
	values: DiscordNotificationBuilderValues,
): string | null {
	const parsedWebhook = parseDiscordWebhookUrl(values.discordWebhookUrl);
	if (!parsedWebhook) {
		return null;
	}

	const config: DiscordNotificationConfig = {
		token: parsedWebhook.token,
		webhookId: parsedWebhook.webhookId,
	};

	const botName = normalizeString(values.discordBotName);
	if (botName !== "") {
		config.username = botName;
	}

	const avatarUrl = normalizeString(values.discordAvatarUrl);
	if (avatarUrl !== "") {
		config.avatarUrl = avatarUrl;
	}

	const threadId = normalizeString(values.discordThreadId) || parsedWebhook.threadId || "";
	if (threadId !== "") {
		config.threadId = threadId;
	}

	return JSON.stringify(config);
}

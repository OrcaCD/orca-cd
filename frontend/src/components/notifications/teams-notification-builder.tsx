type TeamsNotificationConfig = {
	host: string;
	title?: string;
};

type TeamsNotificationBuilderValues = {
	teamsHost: string;
	teamsTitle: string;
};

export function isValidTeamsHost(rawUrl: string): boolean {
	let parsed: URL;
	try {
		parsed = new URL(rawUrl.trim());
	} catch {
		return false;
	}

	if (parsed.protocol !== "https:") {
		return false;
	}

	if (parsed.hostname.trim() === "") {
		return false;
	}

	if (parsed.hash !== "") {
		return false;
	}

	return true;
}

export function buildTeamsNotificationConfig(
	values: TeamsNotificationBuilderValues,
): string | null {
	const host = values.teamsHost.trim();
	if (!isValidTeamsHost(host)) {
		return null;
	}

	const config: TeamsNotificationConfig = { host };
	const title = values.teamsTitle.trim();
	if (title !== "") {
		config.title = title;
	}

	return JSON.stringify(config);
}

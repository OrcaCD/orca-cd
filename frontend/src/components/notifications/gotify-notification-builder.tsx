type GotifyNotificationConfig = {
	serverUrl: string;
	appToken: string;
	priority: number;
	customPath?: string;
};

type GotifyNotificationBuilderValues = {
	gotifyServerUrl: string;
	gotifyAppToken: string;
	gotifyPriority: string;
	gotifyCustomPath: string;
};

const gotifyTokenPattern = /^A[-._A-Za-z0-9]{14}$/;

export function isValidGotifyAppToken(appToken: string): boolean {
	return gotifyTokenPattern.test(appToken.trim());
}

export function parseGotifyPriority(priority: string): number | null {
	const trimmedPriority = priority.trim();
	if (!/^-?\d+$/.test(trimmedPriority)) {
		return null;
	}

	const parsedPriority = Number.parseInt(trimmedPriority, 10);
	if (parsedPriority < -2 || parsedPriority > 10) {
		return null;
	}

	return parsedPriority;
}

export function buildGotifyNotificationConfig(
	values: GotifyNotificationBuilderValues,
): string | null {
	const serverUrl = values.gotifyServerUrl.trim();
	const appToken = values.gotifyAppToken.trim();
	const priority = parseGotifyPriority(values.gotifyPriority);
	if (serverUrl === "" || appToken === "" || priority === null) {
		return null;
	}

	const config: GotifyNotificationConfig = { serverUrl, appToken, priority };
	const customPath = values.gotifyCustomPath.trim();
	if (customPath !== "") {
		config.customPath = customPath;
	}

	return JSON.stringify(config);
}

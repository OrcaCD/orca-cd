const LOGIN_REDIRECT_KEY = "orca-login-redirect";
// A login after that goes to the start page, not to a page the user gave up on.
const LOGIN_REDIRECT_LIFETIME_MS = 10 * 60 * 1000; // 10 minutes

const LAST_LOGIN_KEY = "orca-last-login";
// Same as tokenExpiry in backend/internal/hub/auth/jwt.go
const SESSION_LIFETIME_MS = 24 * 60 * 60 * 1000; // 24 hours

export const PASSKEY_LOGIN = "passkey";

// Remembers the page to go back to while the user logs in. Session storage
// outlives the redirects of an OIDC login, but not the tab.
export function rememberLoginRedirect(url: string) {
	try {
		sessionStorage.setItem(LOGIN_REDIRECT_KEY, JSON.stringify({ url, at: Date.now() }));
	} catch {
		// Without storage, the user ends up on the start page
	}
}

// Returns the page to go back to after logging in, once. Only pages of this
// origin are allowed, so the value can't send the user anywhere else.
export function takeLoginRedirect(): string | null {
	let stored: unknown;
	try {
		const raw = sessionStorage.getItem(LOGIN_REDIRECT_KEY);
		sessionStorage.removeItem(LOGIN_REDIRECT_KEY);
		stored = raw ? JSON.parse(raw) : null;
	} catch {
		return null;
	}
	if (
		typeof stored === "object" &&
		stored !== null &&
		"url" in stored &&
		"at" in stored &&
		typeof stored.url === "string" &&
		typeof stored.at === "number" &&
		stored.url.startsWith("/") &&
		URL.parse(stored.url, window.location.origin)?.origin === window.location.origin &&
		Date.now() - stored.at < LOGIN_REDIRECT_LIFETIME_MS
	) {
		return stored.url;
	}
	return null;
}

// Remembers how the user logs in: with a passkey or the ID of an OIDC provider.
// Call it when the login starts, so a failed one isn't repeated automatically.
export function rememberLogin(method: string) {
	try {
		localStorage.setItem(LAST_LOGIN_KEY, JSON.stringify({ method, at: Date.now() }));
	} catch {
		// Without storage, the user picks the login method every time
	}
}

export function forgetLogin() {
	try {
		localStorage.removeItem(LAST_LOGIN_KEY);
	} catch {
		// Nothing was stored either
	}
}

// Returns the last login method if its session has expired. A session that ended
// earlier was revoked, for example by "Sign out everywhere", and must not come
// back without the user asking for it.
export function expiredLoginMethod(): string | null {
	let stored: unknown;
	try {
		stored = JSON.parse(localStorage.getItem(LAST_LOGIN_KEY) ?? "null");
	} catch {
		return null;
	}
	if (
		typeof stored === "object" &&
		stored !== null &&
		"method" in stored &&
		"at" in stored &&
		typeof stored.method === "string" &&
		typeof stored.at === "number" &&
		Date.now() - stored.at >= SESSION_LIFETIME_MS
	) {
		return stored.method;
	}
	return null;
}

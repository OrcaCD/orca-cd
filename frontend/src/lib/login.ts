const LOGIN_REDIRECT_KEY = "orca-login-redirect";
// A login after that goes to the start page, not to a page the user gave up on.
const LOGIN_REDIRECT_LIFETIME_MS = 10 * 60 * 1000; // 10 minutes

const LAST_LOGIN_KEY = "orca-last-login";
// Same as tokenExpiry in backend/internal/hub/auth/jwt.go
const SESSION_LIFETIME_MS = 24 * 60 * 60 * 1000; // 24 hours
// The hub issues the session a moment before or after the login is stored
const SESSION_LIFETIME_TOLERANCE_MS = 60 * 1000; // 1 minute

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

function isSameOriginPath(url: string): boolean {
	try {
		return (
			url.startsWith("/") && new URL(url, window.location.origin).origin === window.location.origin
		);
	} catch {
		return false;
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
		isSameOriginPath(stored.url) &&
		Date.now() - stored.at < LOGIN_REDIRECT_LIFETIME_MS
	) {
		return stored.url;
	}
	return null;
}

// Remembers how the user logs in: with a passkey or the ID of an OIDC provider.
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

// Returns the last login method if its session ran its full lifetime.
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
		Date.now() - stored.at >= SESSION_LIFETIME_MS - SESSION_LIFETIME_TOLERANCE_MS
	) {
		return stored.method;
	}
	return null;
}

// Call it when the hub rejected the session. One that ended early was revoked,
// for example by "Sign out everywhere", or the login failed. Neither may be
// repeated later without the user asking for it.
export function forgetUnexpiredLogin() {
	if (!expiredLoginMethod()) {
		forgetLogin();
	}
}

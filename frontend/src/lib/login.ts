const LOGIN_REDIRECT_KEY = "orca-login-redirect";
// A login after that goes to the start page, not to a page the user gave up on.
const LOGIN_REDIRECT_LIFETIME_MS = 10 * 60 * 1000; // 10 minutes

const LAST_LOGIN_KEY = "orca-last-login";
const PENDING_LOGIN_KEY = "orca-pending-login";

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

// Only pages of this origin are allowed, so the stored value can't send the user
// anywhere else.
function isSameOriginPath(url: string): boolean {
	try {
		return (
			url.startsWith("/") && new URL(url, window.location.origin).origin === window.location.origin
		);
	} catch {
		return false;
	}
}

function readLoginRedirect(): { url: string; at: number } | null {
	let stored: unknown;
	try {
		stored = JSON.parse(sessionStorage.getItem(LOGIN_REDIRECT_KEY) ?? "null");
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
		isSameOriginPath(stored.url)
	) {
		return { url: stored.url, at: stored.at };
	}
	return null;
}

export function forgetLoginRedirect() {
	try {
		sessionStorage.removeItem(LOGIN_REDIRECT_KEY);
	} catch {
		// Nothing was stored either
	}
}

// Returns the page to go back to after logging in, once.
export function takeLoginRedirect(): string | null {
	const stored = readLoginRedirect();
	forgetLoginRedirect();
	return stored && Date.now() - stored.at < LOGIN_REDIRECT_LIFETIME_MS ? stored.url : null;
}

// Keeps the page for a login from the login page it led to, which can start long
// after the session expired in a tab the user wasn't looking at.
export function renewLoginRedirect() {
	const stored = readLoginRedirect();
	if (stored) {
		rememberLoginRedirect(stored.url);
	}
}

// Remembers how the user logged in: with a passkey or the ID of an OIDC provider.
export function rememberLogin(method: string) {
	try {
		sessionStorage.removeItem(PENDING_LOGIN_KEY);
		localStorage.setItem(LAST_LOGIN_KEY, method);
	} catch {
		// Without storage, the user picks the login method every time
	}
}

export function hasLastLogin(): boolean {
	try {
		return localStorage.getItem(LAST_LOGIN_KEY) !== null;
	} catch {
		return false;
	}
}

// Returns how the user logged in and forgets it, so an automatic login is only
// tried once. A successful one is remembered again.
export function takeLastLogin(): string | null {
	try {
		const method = localStorage.getItem(LAST_LOGIN_KEY);
		localStorage.removeItem(LAST_LOGIN_KEY);
		return method;
	} catch {
		return null;
	}
}

export function forgetLogin() {
	takeLastLogin();
	setPendingLogin(null);
}

// An OIDC login leaves the page, so it is only remembered once the user is back
// with a session.
export function setPendingLogin(providerId: string | null) {
	try {
		if (providerId) {
			sessionStorage.setItem(PENDING_LOGIN_KEY, providerId);
		} else {
			sessionStorage.removeItem(PENDING_LOGIN_KEY);
		}
	} catch {
		// Without storage, the user picks the login method every time
	}
}

export function confirmPendingLogin() {
	try {
		const providerId = sessionStorage.getItem(PENDING_LOGIN_KEY);
		if (providerId) {
			rememberLogin(providerId);
		}
	} catch {
		// Nothing was stored either
	}
}

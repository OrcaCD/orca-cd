import { test, expect, type BrowserContext, type Page } from "@playwright/test";
import { APP_URL } from "./const.ts";
import { decodeJwt } from "jose";
import { api } from "./helpers/api.ts";
import { AUTH_COOKIE, forgeToken } from "./helpers/jwt.ts";
import { gotoApp } from "./helpers/navigation.ts";
import { signInAtMock } from "./helpers/oidc-mock.ts";
import {
	clickProvider,
	createMockUser,
	createProvider,
	deleteProviders,
	getProfile,
	providerButton,
	type ApiOidcProvider,
} from "./helpers/oidc.ts";
import { cleanup, createActiveUser, openSession, signOutUi } from "./helpers/users.ts";

const DAY_S = 24 * 60 * 60;

// Created through the API as admin, the tests themselves use sessions of their own
let adminContext: BrowserContext;
let admin: Page;
let provider: ApiOidcProvider;

test.beforeAll(async ({ browser }) => {
	adminContext = await browser.newContext({
		baseURL: APP_URL,
		storageState: "playwright/.auth/user.json",
	});
	admin = await adminContext.newPage();
	await admin.goto("/api/v1/health");
	provider = await createProvider(admin);
});

test.afterEach(async () => {
	await cleanup(admin);
});

test.afterAll(async () => {
	await deleteProviders(admin, [provider.id]);
	await adminContext.close();
});

async function getSessionToken(page: Page) {
	const cookie = (await page.context().cookies()).find(({ name }) => name === AUTH_COOKIE);
	expect(cookie, "the page has a session").toBeDefined();
	return cookie!.value;
}

async function setSessionToken(page: Page, value: string) {
	await page.context().addCookies([
		{
			name: AUTH_COOKIE,
			value,
			domain: new URL(APP_URL).hostname,
			path: "/",
			httpOnly: true,
			secure: true,
			sameSite: "Strict",
		},
	]);
}

/** The same session, a minute after it ran its full lifetime */
function expired(token: string) {
	const exp = Math.floor(Date.now() / 1000) - 60;
	return forgeToken({ ...decodeJwt(token), iat: exp - DAY_S, nbf: exp - DAY_S, exp });
}

async function expireSession(page: Page) {
	await setSessionToken(page, expired(await getSessionToken(page)));
}

/** Revokes the session like another device does, so this browser keeps its cookie */
async function revokeSession(page: Page) {
	const token = await getSessionToken(page);
	expect((await api(page, "POST", "/auth/logout-all")).status).toBe(200);
	await setSessionToken(page, token);
}

/** An open page notices the end of its session, which would race with the next navigation */
async function closeApp(page: Page) {
	await page.goto("about:blank");
}

/** The user comes back to the login page an hour later */
async function ageLoginRedirect(page: Page) {
	await page.evaluate(() => {
		const key = "orca-login-redirect";
		const stored = JSON.parse(sessionStorage.getItem(key)!);
		sessionStorage.setItem(key, JSON.stringify({ ...stored, at: stored.at - 60 * 60 * 1000 }));
	});
}

/** SWR ignores a focus right after the page was loaded, so it is repeated */
async function focusUntil(page: Page, assertion: () => Promise<void>) {
	await expect(async () => {
		await page.evaluate(() => window.dispatchEvent(new Event("focus")));
		await assertion();
	}).toPass({ timeout: 15_000 });
}

async function signInWithProvider(page: Page) {
	const user = await createMockUser();
	await clickProvider(page, provider);
	await signInAtMock(page, user.sub);
	await page.waitForURL("/");
	await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
	return user;
}

function recordLoginAttempts(page: Page) {
	const attempts: string[] = [];
	page.on("request", (request) => {
		const { pathname } = new URL(request.url());
		if (pathname.endsWith("/auth/passkeys/login/begin") || pathname.endsWith("/authorize")) {
			attempts.push(pathname);
		}
	});
	return attempts;
}

async function expectStaysSignedOut(page: Page, attempts: string[]) {
	await expect(page.getByRole("button", { name: "Sign in with a passkey" })).toBeEnabled();
	await page.waitForLoadState("networkidle");
	expect(attempts).toEqual([]);
	expect(new URL(page.url()).pathname).toBe("/login");
}

test.describe("expired session", () => {
	test("signs in with the last provider and returns to the page", async ({ browser }) => {
		const { page } = await openSession(browser);
		const user = await signInWithProvider(page);
		await closeApp(page);
		await expireSession(page);

		await page.goto("/applications?from=bookmark");

		await expect(page.getByRole("heading", { name: "Applications", exact: true })).toBeVisible();
		await expect(page).toHaveURL("/applications?from=bookmark");
		expect((await getProfile(page)).email).toBe(user.email);
	});

	test("signs in with the passkey and returns to the page", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await closeApp(user.page);
		await expireSession(user.page);

		await user.page.goto("/applications");

		await expect(
			user.page.getByRole("heading", { name: "Applications", exact: true }),
		).toBeVisible();
		expect((await getProfile(user.page)).email).toBe(user.email);
	});

	test("is noticed by a page that is already open", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await gotoApp(user.page, "/applications");
		await expect(
			user.page.getByRole("heading", { name: "Applications", exact: true }),
		).toBeVisible();
		await expireSession(user.page);

		const login = user.page.waitForResponse((r) => r.url().endsWith("/passkeys/login/finish"));
		await focusUntil(user.page, () => user.page.waitForURL("/login", { timeout: 1_000 }));

		expect((await login).status()).toBe(200);
		await user.page.waitForURL("/applications");
		expect((await getProfile(user.page)).email).toBe(user.email);
	});

	test("is noticed when saving the profile", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await gotoApp(user.page, "/settings/profile");
		const name = user.page.getByRole("textbox", { name: "Name" });
		await name.fill("New name");
		await expireSession(user.page);

		const login = user.page.waitForResponse((r) => r.url().endsWith("/passkeys/login/finish"));
		await name.press("Enter");

		expect((await login).status()).toBe(200);
		await expect(name).toHaveValue(user.name);
		await expect(user.page).toHaveURL("/settings/profile");
	});

	test("shows why the hub rejected the automatic login", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await closeApp(user.page);
		await expireSession(user.page);
		await user.page.route("**/auth/passkeys/login/finish", (route) =>
			route.fulfill({ status: 401, json: { error: "passkey authentication failed" } }),
		);

		await user.page.goto("/login");

		await expect(user.page.getByText("passkey authentication failed")).toBeVisible();
	});

	test("waits for the focus and still returns to the page", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await closeApp(user.page);
		await expireSession(user.page);
		await user.page.addInitScript(() => {
			document.hasFocus = () => false;
		});
		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/applications");
		await user.page.waitForURL("/login");
		await expectStaysSignedOut(user.page, attempts);

		await ageLoginRedirect(user.page);
		await user.page.evaluate(() => window.dispatchEvent(new Event("focus")));

		await user.page.waitForURL("/applications");
		expect((await getProfile(user.page)).email).toBe(user.email);
	});

	test("stays signed out while the hub is unavailable", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await gotoApp(user.page, "/applications");
		await revokeSession(user.page);
		await focusUntil(user.page, () => user.page.waitForURL("/login", { timeout: 1_000 }));

		const attempts = recordLoginAttempts(user.page);
		let failures = 0;
		await user.page.route("**/api/v1/auth/profile", async (route) => {
			failures++;
			await route.fulfill({ status: 502, body: "" });
		});
		await focusUntil(user.page, async () => expect(failures).toBeGreaterThan(0));

		await expectStaysSignedOut(user.page, attempts);
	});

	test("does not repeat a failing session check", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		let requests = 0;
		await user.page.route("**/api/v1/auth/profile", async (route) => {
			requests++;
			await route.fulfill({ status: 502, body: "" });
		});

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/login");

		await expectStaysSignedOut(user.page, attempts);
		expect(requests).toBeLessThan(5);
	});

	test("returns every tab to its page after a login in one of them", async ({ browser }) => {
		const { page: first, context } = await openSession(browser);
		await signInWithProvider(first);
		await closeApp(first);
		await expireSession(first);
		await context.addInitScript(() => {
			document.hasFocus = () => false;
		});
		const second = await context.newPage();
		await first.goto("/applications");
		await second.goto("/agents");
		for (const page of [first, second]) {
			await page.waitForURL("/login");
			await expect(providerButton(page, provider)).toBeVisible();
			await ageLoginRedirect(page);
		}

		await first.evaluate(() => window.dispatchEvent(new Event("focus")));
		await first.waitForURL("/applications");
		await expect(first.getByRole("heading", { name: "Applications", exact: true })).toBeVisible();
		await focusUntil(second, () => second.waitForURL("/agents", { timeout: 1_000 }));
	});

	test("does not ask again after the automatic login was left", async ({ browser }) => {
		const { page } = await openSession(browser);
		await signInWithProvider(page);
		await closeApp(page);
		await expireSession(page);
		// The identity provider asks for the login again
		await page.context().clearCookies({ domain: "host.docker.internal" });

		await page.goto("/login");
		await page.waitForURL((url) => url.hostname === "host.docker.internal");

		const attempts = recordLoginAttempts(page);
		await page.goto("/login");
		await expect(providerButton(page, provider)).toBeVisible();
		await expectStaysSignedOut(page, attempts);
	});
});

test.describe("no automatic login", () => {
	test("after signing out", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		const token = await getSessionToken(user.page);
		await signOutUi(user.page);
		await setSessionToken(user.page, expired(token));

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/applications");
		await user.page.waitForURL("/login");
		await expectStaysSignedOut(user.page, attempts);
	});

	test("after the session was revoked", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await revokeSession(user.page);
		await closeApp(user.page);

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/applications");
		await user.page.waitForURL("/login");
		await expectStaysSignedOut(user.page, attempts);
	});

	test("after the session was revoked and expired before the next visit", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await revokeSession(user.page);
		await closeApp(user.page);
		await expireSession(user.page);

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/applications");
		await user.page.waitForURL("/login");
		await expectStaysSignedOut(user.page, attempts);
	});

	test("after signing out everywhere with an expired session", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await gotoApp(user.page, "/settings/security");
		await user.page.getByRole("button", { name: "Sign out everywhere" }).click();
		await expireSession(user.page);

		const attempts = recordLoginAttempts(user.page);
		await user.page
			.getByRole("dialog")
			.getByRole("button", { name: "Sign out everywhere" })
			.click();
		await user.page.waitForURL("/login");
		await expectStaysSignedOut(user.page, attempts);
	});

	test("after a failed login", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await closeApp(user.page);
		await expireSession(user.page);

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/login?error=access_denied");
		await expectStaysSignedOut(user.page, attempts);
	});
});

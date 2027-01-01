import { test, expect, type BrowserContext, type Page } from "@playwright/test";
import { APP_URL } from "./const.ts";
import { AUTH_COOKIE } from "./helpers/jwt.ts";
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

const LAST_LOGIN_KEY = "orca-last-login";
const DAY_MS = 24 * 60 * 60 * 1000;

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

/** Ends the session like the browser does, which drops the cookie when it expires */
async function endSession(page: Page) {
	await page.context().clearCookies({ name: AUTH_COOKIE });
}

/** Moves the last login a day back, as if the session ran its full lifetime */
async function ageLastLogin(page: Page) {
	await page.evaluate(
		([key, age]) => {
			const stored = localStorage.getItem(key);
			if (stored) {
				const login = JSON.parse(stored);
				localStorage.setItem(key, JSON.stringify({ ...login, at: login.at - age }));
			}
		},
		[LAST_LOGIN_KEY, DAY_MS] as const,
	);
}

async function expireSession(page: Page) {
	await ageLastLogin(page);
	await endSession(page);
}

async function signInWithProvider(page: Page) {
	const user = await createMockUser();
	await clickProvider(page, provider);
	await signInAtMock(page, user.sub);
	await page.waitForURL("/");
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
		await expireSession(page);

		await page.goto("/applications?from=bookmark");

		await expect(page.getByRole("heading", { name: "Applications", exact: true })).toBeVisible();
		await expect(page).toHaveURL("/applications?from=bookmark");
		expect((await getProfile(page)).email).toBe(user.email);
	});

	test("signs in with the passkey and returns to the page", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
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
		await expect(async () => {
			// SWR ignores a focus right after the page was loaded
			await user.page.evaluate(() => window.dispatchEvent(new Event("focus")));
			await user.page.waitForURL("/login", { timeout: 1_000 });
		}).toPass({ timeout: 15_000 });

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
		await expireSession(user.page);
		await user.page.route("**/auth/passkeys/login/finish", (route) =>
			route.fulfill({ status: 401, json: { error: "passkey authentication failed" } }),
		);

		await user.page.goto("/login");

		await expect(user.page.getByText("passkey authentication failed")).toBeVisible();
	});

	test("does not ask again after the automatic login was left", async ({ browser }) => {
		const { page } = await openSession(browser);
		await signInWithProvider(page);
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
		await ageLastLogin(user.page);
		await signOutUi(user.page);

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/applications");
		await user.page.waitForURL("/login");
		await expectStaysSignedOut(user.page, attempts);
	});

	test("after the session was revoked", async ({ browser }) => {
		const user = await createActiveUser(admin, browser);
		await endSession(user.page);

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/applications");
		await user.page.waitForURL("/login");
		await expectStaysSignedOut(user.page, attempts);

		// Nor when the revoked session would have expired by now
		await ageLastLogin(user.page);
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
		await expireSession(user.page);

		const attempts = recordLoginAttempts(user.page);
		await user.page.goto("/login?error=access_denied");
		await expectStaysSignedOut(user.page, attempts);
	});
});

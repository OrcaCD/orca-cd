import { createHash, randomBytes, randomInt } from "node:crypto";
import { test, expect, request, type Page } from "@playwright/test";
import { ADMIN_ROLE_ID, APP_URL } from "./const.ts";
import { deleteApiTokens, listApiTokens } from "./helpers/api-tokens.ts";
import { gotoApp } from "./helpers/navigation.ts";
import { uniqueId } from "./helpers/oidc.ts";
import { cleanup, createActiveUser, signOutUi } from "./helpers/users.ts";

// Where the MCP client listens for the answer. Nothing listens there, the
// browser gets a stub page instead.
const REDIRECT_URI = "http://127.0.0.1:43123/callback";
const CALLBACK_PATTERN = /^http:\/\/127\.0\.0\.1:43123\/callback\?/;
// The router turns this into 100000 when it parses the query, which the client
// would reject as a state it never sent.
const STATE = "1e5";

const createdTokens: string[] = [];

test.afterEach(async ({ page }) => {
	if (createdTokens.length > 0) {
		await deleteApiTokens(page, createdTokens.splice(0));
	}
	await cleanup(page);
});

interface OAuthClient {
	name: string;
	clientId: string;
	verifier: string;
}

// Registers a client like an MCP client does, without a session.
async function registerClient(): Promise<OAuthClient> {
	const name = uniqueId("E2E App");
	const context = await request.newContext({
		baseURL: APP_URL,
		storageState: { cookies: [], origins: [] },
		// Registering is rate limited per client IP
		extraHTTPHeaders: { "X-Forwarded-For": `198.18.${randomInt(256)}.${randomInt(1, 255)}` },
	});
	try {
		const response = await context.post("/api/v1/oauth/register", {
			data: { client_name: name, redirect_uris: [REDIRECT_URI] },
		});
		expect(response.status()).toBe(201);
		const { client_id: clientId } = await response.json();
		return { name, clientId, verifier: randomBytes(32).toString("base64url") };
	} finally {
		await context.dispose();
	}
}

function authorizePath(client: OAuthClient, scope = "application:read agent:read") {
	const query = new URLSearchParams({
		response_type: "code",
		client_id: client.clientId,
		redirect_uri: REDIRECT_URI,
		code_challenge: createHash("sha256").update(client.verifier).digest("base64url"),
		code_challenge_method: "S256",
		scope,
		state: STATE,
	});
	return `/oauth/authorize?${query}`;
}

// Answers the redirect to the client with a stub page, as nothing listens there.
async function stubCallback(page: Page) {
	await page.route(CALLBACK_PATTERN, (route) =>
		route.fulfill({ contentType: "text/plain", body: "callback" }),
	);
}

async function waitForCallback(page: Page) {
	await page.waitForURL(CALLBACK_PATTERN);
	return new URL(page.url()).searchParams;
}

async function exchangeCode(client: OAuthClient, code: string) {
	const context = await request.newContext({
		baseURL: APP_URL,
		storageState: { cookies: [], origins: [] },
	});
	try {
		const response = await context.post("/api/v1/oauth/token", {
			form: {
				grant_type: "authorization_code",
				client_id: client.clientId,
				code,
				redirect_uri: REDIRECT_URI,
				code_verifier: client.verifier,
			},
		});
		expect(response.status()).toBe(200);
		return await response.json();
	} finally {
		await context.dispose();
	}
}

function consentHeading(page: Page, client: OAuthClient) {
	return page.getByRole("heading", { name: `Allow ${client.name} to use OrcaCD?` });
}

test.describe("OAuth consent page", () => {
	test("allowing sends a code back to the app", async ({ page }) => {
		const client = await registerClient();
		createdTokens.push(client.name);
		await stubCallback(page);

		await gotoApp(page, authorizePath(client));
		await expect(consentHeading(page, client)).toBeVisible();
		await expect(page.getByText("http://127.0.0.1:43123")).toBeVisible();
		// The user drops a permission the app asked for
		await page.locator('label[for="oauth-scope-agent:read"]').click();
		await page.getByRole("button", { name: "Allow", exact: true }).click();

		const params = await waitForCallback(page);
		expect(params.get("state")).toBe(STATE);
		expect(params.get("iss")).toBe(APP_URL);
		const tokens = await exchangeCode(client, params.get("code") ?? "");
		expect(tokens.scope).toBe("application:read");
		expect(tokens.refresh_token).toMatch(/^orca_rt_/);

		const token = (await listApiTokens(page)).find(({ name }) => name === client.name);
		expect(token?.scopes).toEqual(["application:read"]);
		await gotoApp(page, "/settings/api-tokens");
		await expect(
			page.getByRole("row").filter({ hasText: client.name }).getByText("App", { exact: true }),
		).toBeVisible();
	});

	test("denying tells the app", async ({ page }) => {
		const client = await registerClient();
		await stubCallback(page);

		await gotoApp(page, authorizePath(client));
		await expect(consentHeading(page, client)).toBeVisible();
		await page.getByRole("button", { name: "Deny" }).click();

		const params = await waitForCallback(page);
		expect(params.get("error")).toBe("access_denied");
		expect(params.get("state")).toBe(STATE);
		expect(params.get("code")).toBeNull();
		expect((await listApiTokens(page)).some(({ name }) => name === client.name)).toBe(false);
	});

	test("an invalid request goes back to the app only on a click", async ({ page }) => {
		const client = await registerClient();
		await stubCallback(page);

		await gotoApp(page, authorizePath(client, "admin"));
		await expect(page.getByRole("heading", { name: "The app can't be connected" })).toBeVisible();
		await expect(page).toHaveURL(/\/oauth\/authorize\?/);

		await page.getByRole("button", { name: "Back to http://127.0.0.1:43123" }).click();
		const params = await waitForCallback(page);
		expect(params.get("error")).toBe("invalid_scope");
		expect(params.get("state")).toBe(STATE);
	});

	test("returns to the request after logging in", async ({ page, browser }) => {
		// A user of its own, as the passkey of the setup login is used by other tests
		const user = await createActiveUser(page, browser, { roleIds: [ADMIN_ROLE_ID] });
		await signOutUi(user.page);
		const client = await registerClient();
		await stubCallback(user.page);

		await gotoApp(user.page, authorizePath(client));
		await user.page.waitForURL("/login");
		await user.page.getByRole("button", { name: "Sign in with a passkey" }).click();

		await expect(consentHeading(user.page, client)).toBeVisible();
		await user.page.getByRole("button", { name: "Allow", exact: true }).click();
		const params = await waitForCallback(user.page);
		expect(params.get("state")).toBe(STATE);
		await exchangeCode(client, params.get("code") ?? "");
	});

	test("returns to the request when the session ends on the consent page", async ({
		page,
		browser,
	}) => {
		const user = await createActiveUser(page, browser, { roleIds: [ADMIN_ROLE_ID] });
		const client = await registerClient();

		await gotoApp(user.page, authorizePath(client));
		await expect(consentHeading(user.page, client)).toBeVisible();
		await user.context.clearCookies();
		await user.page.getByRole("button", { name: "Allow", exact: true }).click();

		await user.page.waitForURL("/login");
		await user.page.getByRole("button", { name: "Sign in with a passkey" }).click();
		await expect(consentHeading(user.page, client)).toBeVisible();
	});
});

import { test, expect, type Cookie, type Page } from "@playwright/test";
import { DEMO_EMAIL, DEMO_URL } from "./const.ts";
import { api } from "./helpers/api.ts";
import { startDemoHub, stopDemoHub } from "./helpers/demo-hub.ts";
import { expectToast, signOutUi } from "./helpers/users.ts";

const BLOCKED_MESSAGE = "This action is not allowed in demo mode.";
const BANNER_MESSAGE = "Demo mode: data is read-only.";
const REDACTED = "hidden in demo mode";

const WEB_APP = { id: "demo-app-web", name: "Demo Web App" };
const MONITORING_APP = { id: "demo-app-monitoring", name: "Monitoring Stack" };
const WORKER_APP = { id: "demo-app-worker", name: "Background Worker" };

function demoApi(page: Page, method: string, path: string, body?: unknown) {
	return api(page, method, path, body, DEMO_URL);
}

async function names(page: Page, path: string) {
	const { status, body } = await demoApi(page, "GET", path);
	expect(status).toBe(200);
	return (body as { name: string }[]).map((item) => item.name).sort();
}

test.beforeAll(async () => {
	test.setTimeout(120_000);
	await startDemoHub();
});

test.afterAll(() => {
	stopDemoHub();
});

test.describe("signed out", () => {
	test("the public demo signs in without a password or passkey", async ({ page }) => {
		await page.goto("/login");

		await expect(page).toHaveTitle(/Login/);
		const explore = page.getByRole("button", { name: "Explore demo", exact: true });
		await expect(explore).toBeVisible();
		await expect(page.locator("input[type=password]")).toHaveCount(0);
		await explore.click();
		await page.waitForURL("/");

		await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
		await expect(page.getByText(BANNER_MESSAGE)).toBeVisible();
	});

	test("the setup status marks the hub as demo and no setup is needed", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", "/auth/setup");

		expect(status).toBe(200);
		expect(body).toMatchObject({ needsSetup: false, demo: true, localAuthEnabled: true });

		await page.goto("/register");
		await page.waitForURL("/login");
	});

	test("passkey enrollment is blocked in the public demo", async ({ page }) => {
		for (const path of ["/auth/passkeys/register/begin", "/auth/passkeys/login/begin"]) {
			expect((await demoApi(page, "POST", path, {})).status).toBe(403);
		}
	});

	test("the data requires a login", async ({ page }) => {
		for (const path of [
			"/auth/profile",
			"/applications",
			"/admin/users",
			"/admin/system-info",
			"/admin/diagnostics",
		]) {
			const { status } = await demoApi(page, "GET", path);
			expect(status, path).toBe(401);
		}
	});

	test("webhooks are rejected", async ({ page }) => {
		for (const path of ["/webhooks/repositories/demo-repository", "/github-actions"]) {
			const { status, body } = await demoApi(page, "POST", path, {});
			expect({ status, body }, path).toEqual({ status: 403, body: BLOCKED_MESSAGE });
		}
	});
});

test.describe("signed in", () => {
	let cookies: Cookie[];

	// One login for all tests, the login endpoint is rate limited
	test.beforeAll(async ({ browser }) => {
		const context = await browser.newContext({ baseURL: DEMO_URL });
		try {
			const page = await context.newPage();
			const { status } = await demoApi(page, "POST", "/auth/demo");
			expect(status).toBe(200);
			cookies = (await context.storageState()).cookies;
		} finally {
			await context.close();
		}
	});

	test.beforeEach(async ({ context }) => {
		await context.addCookies(cookies);
	});

	test("the demo user is an admin and the pages show the banner", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", "/auth/profile");
		expect(status).toBe(200);
		expect(body).toMatchObject({
			email: DEMO_EMAIL,
			name: "Demo User",
			isAdmin: true,
			demo: true,
		});

		for (const path of ["/", "/applications", "/agents", "/repositories", "/admin/users"]) {
			await page.goto(path);
			await expect(page.getByText(BANNER_MESSAGE), path).toBeVisible();
		}
	});

	test("the seeded data is available", async ({ page }) => {
		expect(await names(page, "/applications")).toEqual(
			[WEB_APP.name, MONITORING_APP.name, WORKER_APP.name].sort(),
		);
		expect(await names(page, "/repositories")).toEqual([
			"OrcaCD/demo-app",
			"OrcaCD/demo-infrastructure",
		]);
		expect(await names(page, "/notifications")).toEqual(["Slack alerts", "Team Discord"]);
		expect(await names(page, "/api-tokens")).toEqual([
			"Backup script",
			"GitHub Actions",
			"Old deploy script",
		]);
		expect(await names(page, "/admin/api-tokens")).toEqual([
			"Backup script",
			"GitHub Actions",
			"Grafana",
			"Old deploy script",
		]);

		const agents = await demoApi(page, "GET", "/agents");
		expect(agents.status).toBe(200);
		expect(
			(agents.body as { name: string; status: string }[]).map(({ name, status }) => ({
				name,
				status,
			})),
		).toEqual(
			expect.arrayContaining([
				{ name: "Prod Server", status: "online" },
				{ name: "Staging Server", status: "offline" },
			]),
		);

		const users = await demoApi(page, "GET", "/admin/users");
		expect(users.status).toBe(200);
		expect((users.body as { email: string }[]).map((user) => user.email).sort()).toEqual([
			DEMO_EMAIL,
			"sam@orcacd.dev",
		]);

		const audit = await demoApi(page, "GET", "/admin/audit-logs");
		expect(audit.status).toBe(200);
		expect(audit.body.items.length).toBeGreaterThan(0);
	});

	test("the seeded applications are listed", async ({ page }) => {
		await page.goto("/applications");

		for (const app of [WEB_APP, MONITORING_APP, WORKER_APP]) {
			await expect(page.getByText(app.name).first(), app.name).toBeVisible();
		}
	});

	test("notification secrets are not exposed", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", "/notifications");
		expect(status).toBe(200);

		const serialized = JSON.stringify(body);
		expect(serialized).not.toContain("demo-token");
		expect(serialized).not.toContain("hooks.slack.com");
	});

	test("the rolled back application explains the rollback", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", `/applications/${MONITORING_APP.id}`);
		expect(status).toBe(200);
		expect(body.rolledBackAt).not.toBeNull();
		expect(body.rolledBackCommit).toBe("5c0a8e2f91d3476b0a8e1d4c6f32b975e1a0d843");
		expect(body.syncStatus).toBe("out_of_sync");
		expect(body.autoSyncPaused).toBe(true);

		const events = await demoApi(page, "GET", `/applications/${MONITORING_APP.id}/events`);
		expect(events.status).toBe(200);
		expect(events.body.items).toEqual(
			expect.arrayContaining([
				expect.objectContaining({ type: "rollback", source: "health_check", status: "succeeded" }),
				expect.objectContaining({ type: "deployment", status: "failed" }),
			]),
		);

		await page.goto(`/applications/${MONITORING_APP.id}/history`);
		await expect(page.getByText("Rolled back — out of sync with Git")).toBeVisible();
		await expect(page.getByText("Auto-sync is paused until you resume it.")).toBeVisible();
	});

	test("a service without automatic image updates still shows its new version", async ({
		page,
	}) => {
		await page.goto(`/applications/${MONITORING_APP.id}/settings/image-polling`);
		await expect(
			page.getByRole("switch", { name: "Update the image of prometheus automatically" }),
		).not.toBeChecked();
		const prometheus = page.getByRole("row", { name: /prometheus/ });
		await expect(prometheus.getByText("Auto update off")).toBeVisible();
		await expect(prometheus.getByText("3.5.1")).toBeVisible();
		await expect(
			page.getByRole("switch", { name: "Update the image of grafana automatically" }),
		).toBeChecked();
	});

	test("the healthy application has no rollback banner", async ({ page }) => {
		await page.goto(`/applications/${WEB_APP.id}/history`);

		await expect(page.getByRole("heading", { name: "History" })).toBeVisible();
		await expect(page.getByText("Rolled back — out of sync with Git")).toHaveCount(0);
	});

	test("settings from x-orcacd in the compose file are read-only", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", `/applications/${WEB_APP.id}`);
		expect(status).toBe(200);
		expect(body).toMatchObject({
			icon: "globe",
			imagePollEnabled: true,
			imagePollIntervalSeconds: 300,
			managedSettings: expect.arrayContaining([
				"icon",
				"imagePollEnabled",
				"imagePollIntervalSeconds",
				"releaseAge.serviceOverrides.web",
			]),
			releaseAge: { serviceOverrides: { web: 3 * 24 * 60 * 60 } },
			composeSettingsEnabled: true,
			composeSettingsDisabledByHub: false,
		});

		await page.goto(`/applications/${WEB_APP.id}/settings/general`);
		await expect(
			page.getByRole("switch", { name: "Settings from the compose file" }),
		).toBeChecked();

		await page.goto(`/applications/${WEB_APP.id}/settings/image-polling`);
		await expect(page.getByRole("switch", { name: "Enable image polling" })).toBeDisabled();
		await expect(page.getByText("Set in the compose file with").first()).toBeVisible();

		await expect(page.getByText("ghcr.io/orcacd/demo-app:1.4.2")).toBeVisible();
		await expect(page.getByLabel("Minimum release age of web", { exact: true })).toBeDisabled();
		await expect(
			page.getByRole("switch", { name: "Update the image of web automatically" }),
		).toBeChecked();

		await page.goto(`/applications/${WEB_APP.id}/settings/rollback`);
		await expect(page.getByRole("switch", { name: "Automatic rollback" })).toBeEnabled();
		await expect(page.getByText("Set in the compose file with")).toHaveCount(0);
	});

	test("environment files come from the demo data and secrets stay hidden", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", `/applications/${WEB_APP.id}/env`);
		expect(status).toBe(200);

		expect(body.files).toHaveLength(1);
		const [file] = body.files;
		expect(file.path).toBe(".env");
		expect(file.entries).toEqual(
			expect.arrayContaining([
				{ key: "APP_ENV", isSecret: false, value: "production", isSet: true },
				{ key: "DATABASE_PASSWORD", isSecret: true, isSet: true },
			]),
		);
		for (const entry of file.entries.filter((entry: { isSecret: boolean }) => entry.isSecret)) {
			expect(entry).not.toHaveProperty("value");
		}

		const monitoring = await demoApi(page, "GET", `/applications/${MONITORING_APP.id}/env`);
		expect(monitoring.status).toBe(200);
		expect(monitoring.body.files.map((file: { path: string }) => file.path)).toEqual([
			"prometheus.env",
			"grafana.env",
		]);

		const unknown = await demoApi(page, "GET", "/applications/does-not-exist/env");
		expect(unknown.status).toBe(404);
	});

	test("containers come from the demo data", async ({ page }) => {
		const web = await demoApi(page, "GET", `/applications/${WEB_APP.id}/containers`);
		expect(web.status).toBe(200);
		expect(web.body.containers).toEqual([
			expect.objectContaining({ service: "web", state: "running" }),
		]);

		const [{ id }] = web.body.containers;
		const inspect = await demoApi(
			page,
			"GET",
			`/applications/${WEB_APP.id}/containers/${id}/inspect`,
		);
		expect(inspect.status).toBe(200);
		expect(JSON.parse(inspect.body.inspectJson).Config).not.toHaveProperty("Env");

		const download = await page.request.get(
			`${DEMO_URL}/api/v1/applications/${WEB_APP.id}/containers/${id}/logs/download`,
		);
		expect(download.status()).toBe(200);
		expect(download.headers()["content-disposition"]).toContain("attachment");
		expect(await download.text()).toContain("listening on port 80");

		const monitoring = await demoApi(page, "GET", `/applications/${MONITORING_APP.id}/containers`);
		expect(monitoring.body.containers.map((c: { service: string }) => c.service)).toEqual([
			"alertmanager",
			"blackbox-exporter",
			"prometheus",
		]);
	});

	test("the monitoring page shows live stats, logs and inspect data", async ({ page }) => {
		await page.goto(`/applications/${WEB_APP.id}/monitoring`);

		const card = (title: string) =>
			page.locator("[data-slot='card']").filter({ has: page.getByText(title, { exact: true }) });
		await expect(card("CPU")).toContainText("of 4 CPUs");
		await expect(card("Memory")).toContainText("of 8");

		const logs = page.getByRole("log", { name: "Logs" });
		await expect(logs).toContainText("payment provider timed out");
		await expect(page.getByText("Log stream ended")).toBeVisible();

		await page.getByRole("tab", { name: "Inspect" }).click();
		await expect(page.locator("[data-slot='code-block']")).toContainText(
			'"Image": "ghcr.io/orcacd/demo-app:1.4.2"',
		);
	});

	test("containers of the offline agent can't be monitored", async ({ page }) => {
		await page.goto(`/applications/${WORKER_APP.id}/monitoring`);

		await expect(page.getByText("Agent is offline")).toBeVisible();
	});

	test("the system information hides the host configuration", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", "/admin/system-info");
		expect(status).toBe(200);

		expect(body.host).toBe(REDACTED);
		expect(body.port).toBe(REDACTED);
		expect(body.trustedProxies).toEqual([REDACTED]);
		expect(body.allowedIps).toEqual([REDACTED]);
	});

	test("the diagnostics page shows sample data in demo mode", async ({ page }) => {
		const { status, body } = await demoApi(page, "GET", "/admin/diagnostics");
		expect(status).toBe(200);
		expect(body.demo).toBe(true);
		expect(body.process.goVersion).toBe("go1.27.0");

		await page.goto("/admin/diagnostics");
		await expect(page.getByText("Sample data")).toBeVisible();
		await expect(page.getByText("No issues detected")).toBeVisible();
		await expect(page.getByText("Hub process")).toBeVisible();
	});

	test("changes are rejected and leave the data untouched", async ({ page }) => {
		const writes: [method: string, path: string, body?: unknown][] = [
			["POST", "/repositories", { url: "https://github.com/x/y", provider: "github" }],
			["PUT", "/repositories/demo-repository", { name: "Renamed" }],
			["DELETE", "/repositories/demo-repository"],
			["POST", "/agents", { name: "New Agent" }],
			["PUT", "/agents/demo-agent", { name: "Renamed" }],
			["POST", "/agents/demo-agent/rotate-token"],
			["DELETE", "/agents/demo-agent"],
			["POST", "/applications", { name: "New App" }],
			["PUT", `/applications/${WEB_APP.id}`, { name: "Renamed" }],
			["DELETE", `/applications/${WEB_APP.id}`],
			["POST", `/applications/${WEB_APP.id}/deploy`],
			["POST", `/applications/${WEB_APP.id}/pull-images`],
			["POST", `/applications/${WEB_APP.id}/deployments/demo-deployment-web-image/rollback`],
			["POST", `/applications/${MONITORING_APP.id}/resume-auto-sync`],
			["PUT", `/applications/${WEB_APP.id}/rollback/settings`, { enabled: false }],
			["PUT", `/applications/${WEB_APP.id}/env`, { files: [] }],
			["POST", `/applications/${WEB_APP.id}/image-webhook`],
			["DELETE", `/applications/${WEB_APP.id}/image-webhook`],
			["POST", "/notifications", { name: "New", type: "slack" }],
			["DELETE", "/notifications/demo-notification-slack"],
			["POST", "/notifications/demo-notification-slack/test"],
			["POST", "/admin/users", { name: "New", email: "new@example.com", roleIds: [] }],
			["PUT", "/admin/users/demo-member", { roleIds: [] }],
			["DELETE", "/admin/users/demo-member"],
			["POST", "/admin/oidc-providers", { name: "SSO" }],
			["PUT", "/auth/profile", { name: "Changed" }],
			["POST", "/auth/passkeys/begin", { name: "Disallowed" }],
			["POST", "/auth/logout-all"],
		];

		for (const [method, path, body] of writes) {
			const { status, body: response } = await demoApi(page, method, path, body);
			expect({ status, response }, `${method} ${path}`).toEqual({
				status: 403,
				response: BLOCKED_MESSAGE,
			});
		}

		expect(await names(page, "/applications")).toHaveLength(3);
		expect(await names(page, "/repositories")).toHaveLength(2);
		expect(await names(page, "/notifications")).toHaveLength(2);
		const profile = await demoApi(page, "GET", "/auth/profile");
		expect(profile.body.name).toBe("Demo User");
	});

	test("blocked actions in the UI explain that they are not allowed", async ({ page }) => {
		await page.goto("/admin/users");
		await page.getByRole("button", { name: "Add User" }).click();

		const dialog = page.getByRole("dialog", { name: "Add User" });
		await dialog.getByLabel("Name", { exact: true }).fill("Blocked User");
		await dialog.getByLabel("Email", { exact: true }).fill("blocked@example.com");
		await dialog.getByRole("button", { name: "Create User" }).click();

		await expectToast(page, "Not allowed in demo mode.");
		await expect(dialog).toBeVisible();
		expect(await names(page, "/admin/users")).toHaveLength(2);
	});

	test("there is no live event stream and agents cannot connect", async ({ page }) => {
		for (const path of ["/events", "/ws"]) {
			const { status } = await demoApi(page, "GET", path);
			expect(status, path).toBe(404);
		}
	});

	test("signing out is allowed", async ({ page }) => {
		await page.goto("/");
		await signOutUi(page);

		const { status } = await demoApi(page, "GET", "/auth/profile");
		expect(status).toBe(401);
	});
});

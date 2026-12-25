import { test, expect, type Page } from "@playwright/test";
import { api, seedRepository, type ApiRepository } from "./helpers/api.ts";
import { deleteRepo } from "./helpers/gitea-mock.ts";
import { gotoApp } from "./helpers/navigation.ts";
import { uniqueId } from "./helpers/oidc.ts";

let repo: ApiRepository;
// The hub waits for the offline agent when an application is added.
const SAVE_TIMEOUT = 20_000;

let agentId = "";
let agentName = "";
let appId = "";
let applicationIds: string[] = [];

async function getSettings(page: Page, id = appId) {
	const { body } = await api(page, "GET", `/applications/${id}`);
	return body as Record<string, unknown> & { name: string };
}

test.beforeEach(async ({ page }) => {
	repo = await seedRepository(
		page,
		`e2e/settings-${uniqueId("repo")}`,
		{},
		{
			branches: {
				main: { files: { "compose.yaml": "services:\n  web:\n    image: busybox:1.37\n" } },
			},
		},
	);
	// The agent never connects; the applications only need it to exist.
	agentName = uniqueId("Settings Agent");
	const agent = await api(page, "POST", "/agents", { name: agentName });
	expect(agent.status).toBe(201);
	agentId = agent.body.id as string;
	const created = await api(page, "POST", "/applications", {
		name: uniqueId("Settings App"),
		repositoryId: repo.id,
		agentId,
		branch: "main",
		path: "compose.yaml",
		imagePollEnabled: true,
		imagePollIntervalSeconds: 600,
	});
	expect(created.status, JSON.stringify(created.body)).toBe(201);
	appId = created.body.id as string;
	applicationIds = [appId];
});

test.afterEach(async ({ page }) => {
	for (const id of applicationIds) {
		await api(page, "DELETE", `/applications/${id}`);
	}
	await api(page, "DELETE", `/agents/${agentId}`);
	await api(page, "DELETE", `/repositories/${repo.id}`);
	await deleteRepo(repo.name);
});

test("saving the general settings keeps the settings changed elsewhere meanwhile", async ({
	page,
}) => {
	await gotoApp(page, `/applications/${appId}/settings/general`);
	const deleteOldImages = page.getByRole("switch", { name: /Delete old images/ });
	await deleteOldImages.click();

	const before = await getSettings(page);
	const refreshed = page.waitForResponse(
		async (response) =>
			response.url().endsWith(`/applications/${appId}`) &&
			response.request().method() === "GET" &&
			(await response.json()).imagePollIntervalSeconds === 900,
	);
	const changed = await api(page, "PUT", `/applications/${appId}`, {
		...before,
		imagePollIntervalSeconds: 900,
	});
	expect(changed.status, JSON.stringify(changed.body)).toBe(200);
	await refreshed;

	await expect(deleteOldImages).toBeChecked();
	await page.getByRole("button", { name: "Save Changes" }).first().click();
	await expect(page.getByText("Application updated")).toBeVisible();

	expect(await getSettings(page)).toMatchObject({
		deleteOldImages: true,
		imagePollEnabled: true,
		imagePollIntervalSeconds: 900,
	});
});

test("image polling can be turned off while its hidden interval is invalid", async ({ page }) => {
	await gotoApp(page, `/applications/${appId}/settings/image-polling`);
	const interval = page.getByLabel("Polling interval (seconds)");
	await interval.fill("30");
	await page.getByRole("switch", { name: "Enable image polling" }).click();
	await expect(interval).toHaveCount(0);
	await page.getByRole("button", { name: "Save Changes" }).first().click();

	await expect(page.getByText("Application updated")).toBeVisible();
	expect(await getSettings(page)).toMatchObject({
		imagePollEnabled: false,
		imagePollIntervalSeconds: 600,
	});
});

test("an application can be added after image polling was tried with an invalid interval", async ({
	page,
}) => {
	const name = uniqueId("Wizard App");
	await gotoApp(page, "/applications");
	await page.getByRole("button", { name: "New Application" }).first().click();
	const dialog = page.getByRole("dialog");
	const next = dialog.getByRole("button", { name: "Next" });

	// Each step is checked before the next one is shown
	await next.click();
	await expect(dialog.locator("#name")).toHaveAttribute("aria-invalid", "true");
	await dialog.locator("#name").fill(name);
	await dialog.locator("#agent-select").click();
	await page.getByRole("option", { name: agentName, exact: true }).click();
	await next.click();

	await dialog.locator("#repository-select").click();
	await page.getByRole("option", { name: repo.name, exact: true }).click();
	await dialog.locator("#branch-select").click();
	await page.getByRole("option", { name: "main", exact: true }).click();
	await dialog
		.getByRole("group", { name: "Compose File", exact: true })
		.getByRole("button", { name: "compose.yaml", exact: true })
		.click();
	await next.click();

	const polling = dialog.getByRole("switch", { name: "Enable image polling" });
	await polling.click();
	await dialog.getByLabel("Polling interval (seconds)").fill("30");
	await polling.click();
	await dialog.getByRole("button", { name: "Add Application" }).click();
	await expect(dialog).toHaveCount(0, { timeout: SAVE_TIMEOUT });

	const { body } = await api(page, "GET", "/applications");
	const created = (body as { id: string; name: string }[]).find((app) => app.name === name);
	expect(created).toBeDefined();
	applicationIds.push(created!.id);
	expect(await getSettings(page, created!.id)).toMatchObject({ imagePollEnabled: false });
});

test("opened error details stay with their event when the history grows", async ({ page }) => {
	const event = (id: string, extra: Record<string, unknown>) => ({
		id,
		createdAt: new Date().toISOString(),
		completedAt: new Date().toISOString(),
		type: "deployment",
		source: "manual",
		status: "succeeded",
		actorName: null,
		commitHash: null,
		commitMessage: null,
		errorMessage: null,
		deploymentId: null,
		deploymentStatus: null,
		...extra,
	});
	const events = [
		event("event-1", { status: "failed", errorMessage: "port is already allocated" }),
	];
	await page.route(`**/api/v1/applications/${appId}/events?*`, (route) =>
		route.fulfill({ json: { items: events, hasMore: false } }),
	);
	await gotoApp(page, `/applications/${appId}/history`);
	await page.getByRole("button", { name: "Table view" }).click();
	await page.getByRole("button", { name: "Error details" }).click();
	const error = page.getByText("port is already allocated");
	await expect(error).toBeVisible();

	events.unshift(
		event("event-2", { status: "failed", errorMessage: "another failure", source: "health_check" }),
	);
	const sync = await api(page, "POST", `/repositories/${repo.id}/sync`);
	expect(sync.status, JSON.stringify(sync.body)).toBeLessThan(300);

	await expect(page.getByRole("row").filter({ hasText: "Failed health check" })).toBeVisible();
	await expect(error).toBeVisible();
	await expect(page.getByText("another failure")).toHaveCount(0);
});

test("an unknown application is reported on all of its pages", async ({ page }) => {
	for (const path of ["details", "history", "settings/general"]) {
		await gotoApp(page, `/applications/does-not-exist/${path}`);
		await expect(page.getByText("Application not found")).toBeVisible();
	}
	await page.getByRole("link", { name: "Back to applications" }).click();
	await expect(page).toHaveURL("/applications");
});

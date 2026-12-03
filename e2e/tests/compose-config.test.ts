import { test, expect, type Page } from "@playwright/test";
import { api, seedRepository, type ApiRepository } from "./helpers/api.ts";
import { commit, deleteRepo } from "./helpers/gitea-mock.ts";
import { gotoApp } from "./helpers/navigation.ts";
import { uniqueId } from "./helpers/oidc.ts";

const services = "services:\n  web:\n    image: busybox:1.37\n";
const managedCompose = `x-orcacd:
  delete-old-images: true
  rollback:
    enabled: true
    health-timeout: 2m
${services}`;

let repo: ApiRepository | undefined;
let agentId = "";
let appId = "";

interface ApiApplication {
	commit: string;
	lastSyncError?: string;
	deleteOldImages: boolean;
	rollback: { enabled: boolean; onDeployFailure: boolean; healthTimeoutSeconds: number };
	managedSettings: string[];
	composeSettingsEnabled: boolean;
}

async function getApplication(page: Page) {
	return (await api(page, "GET", `/applications/${appId}`)).body as ApiApplication;
}

async function syncRepository(page: Page) {
	const sync = await api(page, "POST", `/repositories/${repo!.id}/sync`);
	expect(sync.status, JSON.stringify(sync.body)).toBeLessThan(300);
}

test.describe("Settings from the compose file", () => {
	test.beforeEach(async ({ page }) => {
		repo = await seedRepository(
			page,
			`e2e/compose-config-${uniqueId("repo")}`,
			{},
			{ branches: { main: { files: { "compose.yaml": managedCompose } } } },
		);
		// The agent never connects; the application only needs it to exist.
		const agent = await api(page, "POST", "/agents", { name: uniqueId("Compose Config Agent") });
		expect(agent.status).toBe(201);
		agentId = agent.body.id as string;
		const created = await api(page, "POST", "/applications", {
			name: uniqueId("Compose Config App"),
			repositoryId: repo.id,
			agentId,
			branch: "main",
			path: "compose.yaml",
		});
		expect(created.status, JSON.stringify(created.body)).toBe(201);
		appId = created.body.id as string;
	});

	test.afterEach(async ({ page }) => {
		await api(page, "DELETE", `/applications/${appId}`);
		await api(page, "DELETE", `/agents/${agentId}`);
		if (repo) {
			await api(page, "DELETE", `/repositories/${repo.id}`);
			await deleteRepo(repo.name);
		}
	});

	test("are applied and read-only", async ({ page }) => {
		expect(await getApplication(page)).toMatchObject({
			deleteOldImages: true,
			rollback: { enabled: true, healthTimeoutSeconds: 120 },
			managedSettings: ["deleteOldImages", "rollback.enabled", "rollback.healthTimeoutSeconds"],
		});

		await gotoApp(page, `/applications/${appId}/settings/rollback`);
		const rollback = page.getByRole("switch", { name: "Automatic rollback" });
		await expect(rollback).toBeChecked();
		await expect(rollback).toBeDisabled();
		await expect(page.getByRole("checkbox", { name: "Deploy fails" })).toBeEnabled();
		await expect(page.getByText("Set in the compose file with")).toHaveCount(2);

		await gotoApp(page, `/applications/${appId}/settings/general`);
		await expect(page.getByRole("switch", { name: /Delete old images/ })).toBeDisabled();

		const update = await api(page, "PUT", `/applications/${appId}/rollback/settings`, {
			enabled: false,
			onDeployFailure: true,
			onUnhealthy: true,
			healthTimeoutSeconds: 120,
			pauseAutoSync: true,
		});
		expect(update.status).toBe(409);
		expect(update.body.error).toContain("rollback.enabled");
	});

	test("save next to editable settings and can be turned off", async ({ page }) => {
		await gotoApp(page, `/applications/${appId}/settings/rollback`);
		const deployFails = page.getByRole("checkbox", { name: "Deploy fails" });
		await deployFails.click();
		await expect(deployFails).not.toBeChecked();
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expect
			.poll(async () => (await getApplication(page)).rollback)
			.toMatchObject({ enabled: true, onDeployFailure: false, healthTimeoutSeconds: 120 });

		await gotoApp(page, `/applications/${appId}/settings/general`);
		const composeSettings = page.getByRole("switch", { name: /Settings from the compose file/ });
		await expect(composeSettings).toBeChecked();
		await composeSettings.click();
		await page.getByRole("button", { name: "Save Changes" }).click();
		// The settings keep their values, but can be changed in the UI again.
		await expect.poll(async () => (await getApplication(page)).composeSettingsEnabled).toBe(false);
		expect(await getApplication(page)).toMatchObject({
			deleteOldImages: true,
			rollback: { enabled: true, healthTimeoutSeconds: 120 },
			managedSettings: [],
		});
		await expect(page.getByRole("switch", { name: /Delete old images/ })).toBeEnabled();

		await gotoApp(page, `/applications/${appId}/settings/rollback`);
		await expect(page.getByRole("switch", { name: "Automatic rollback" })).toBeEnabled();
		await expect(page.getByText("Set in the compose file with")).toHaveCount(0);

		await gotoApp(page, `/applications/${appId}/settings/general`);
		await composeSettings.click();
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expect
			.poll(async () => (await getApplication(page)).managedSettings)
			.toEqual(["deleteOldImages", "rollback.enabled", "rollback.healthTimeoutSeconds"]);
		await expect(page.getByRole("switch", { name: /Delete old images/ })).toBeDisabled();
	});

	test("change on sync, and an invalid value fails the sync", async ({ page }) => {
		const { sha } = await commit(repo!.name, {
			files: { "compose.yaml": `x-orcacd:\n  delete-old-images: true\n${services}` },
			message: "Turn off the automatic rollback",
		});
		await syncRepository(page);

		// The removed rollback settings go back to their defaults. The agent
		// never connects, so the application isn't synced and the commit is
		// deployed; without a deployment is covered by the hub tests.
		await expect.poll(async () => (await getApplication(page)).commit).toBe(sha);
		expect(await getApplication(page)).toMatchObject({
			rollback: { enabled: false, healthTimeoutSeconds: 300 },
			managedSettings: ["deleteOldImages"],
		});

		await commit(repo!.name, {
			files: { "compose.yaml": `x-orcacd:\n  rollback:\n    health-timeout: 2h\n${services}` },
			message: "Set an invalid health timeout",
		});
		await syncRepository(page);
		await expect
			.poll(async () => (await getApplication(page)).lastSyncError)
			.toContain("x-orcacd.rollback.health-timeout: must be at most 1h");

		await gotoApp(page, "/applications");
		await expect(
			page.getByText("x-orcacd.rollback.health-timeout", { exact: false }),
		).toBeVisible();
	});
});

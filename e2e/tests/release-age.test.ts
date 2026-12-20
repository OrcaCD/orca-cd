import { test, expect, type Page } from "@playwright/test";
import { api, seedRepository, type ApiRepository } from "./helpers/api.ts";
import { deleteRepo } from "./helpers/gitea-mock.ts";
import { gotoApp } from "./helpers/navigation.ts";
import { uniqueId } from "./helpers/oidc.ts";
import { expectToast } from "./helpers/users.ts";

const day = 24 * 60 * 60;

let repo: ApiRepository | undefined;
let agentId = "";
let appId = "";

// The global minimum applies to every application.
async function resetGlobalReleaseAge(page: Page) {
	const reset = await api(page, "PUT", "/admin/settings/release-age", {
		minimumSeconds: 0,
		allowedRegistries: [],
	});
	expect(reset.status).toBe(200);
}

async function seedApplication(page: Page) {
	repo = await seedRepository(
		page,
		`e2e/release-age-${uniqueId("repo")}`,
		{},
		{
			branches: {
				main: {
					files: {
						"compose.yaml":
							"services:\n  web:\n    image: busybox:1.37\n  db:\n    image: postgres:17\n    x-orcacd:\n      auto-update: false\n",
					},
				},
			},
		},
	);
	// The agent never connects; the application only needs it to exist.
	const agent = await api(page, "POST", "/agents", { name: uniqueId("Release Age Agent") });
	expect(agent.status).toBe(201);
	agentId = agent.body.id as string;
	const created = await api(page, "POST", "/applications", {
		name: uniqueId("Release Age App"),
		repositoryId: repo.id,
		agentId,
		branch: "main",
		path: "compose.yaml",
	});
	expect(created.status, JSON.stringify(created.body)).toBe(201);
	appId = created.body.id as string;
}

test.describe("Release age", () => {
	test.beforeEach(async ({ page }) => {
		// A previous run may have left a global minimum behind.
		await resetGlobalReleaseAge(page);
		await seedApplication(page);
	});

	test.afterEach(async ({ page }) => {
		await resetGlobalReleaseAge(page);
		await api(page, "DELETE", `/applications/${appId}`);
		await api(page, "DELETE", `/agents/${agentId}`);
		if (repo) {
			await api(page, "DELETE", `/repositories/${repo.id}`);
			await deleteRepo(repo.name);
		}
	});

	test("the upcoming updates show the minimum release age before the first check", async ({
		page,
	}) => {
		await gotoApp(page, `/applications/${appId}/settings/image-polling`);
		await expect(page.getByText("Minimum release age: Off")).toBeVisible();
		await expect(page.getByText("No image check yet.", { exact: false })).toBeVisible();
	});

	test("admins can let a service wait less than the global minimum", async ({ page }) => {
		await gotoApp(page, "/admin/release-age");
		await page.getByLabel("Minimum age").fill("2");
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expectToast(page, "Release age settings updated");
		expect((await api(page, "GET", "/settings/release-age")).body).toMatchObject({
			minimumSeconds: 2 * day,
		});

		await gotoApp(page, `/applications/${appId}/settings/image-polling`);
		await expect(page.getByText("Minimum release age: 2 days")).toBeVisible();

		const setService = (minimumSeconds: number) =>
			api(page, "PUT", `/applications/${appId}/release-age/services/web`, { minimumSeconds });
		expect((await setService(day)).status).toBe(200);
		expect((await api(page, "GET", `/applications/${appId}`)).body).toMatchObject({
			releaseAge: { serviceOverrides: { web: day }, exemptServices: ["web"] },
		});
		expect((await setService(3 * day)).status).toBe(200);
		expect((await api(page, "GET", `/applications/${appId}`)).body).toMatchObject({
			releaseAge: { serviceOverrides: { web: 3 * day }, exemptServices: [] },
		});
	});

	test("services can be left out of automatic image updates", async ({ page }) => {
		// auto-update in x-orcacd of a service turns them off and can only be changed there.
		expect((await api(page, "GET", `/applications/${appId}`)).body).toMatchObject({
			autoUpdate: { disabledServices: ["db"] },
			managedSettings: expect.arrayContaining(["autoUpdate.services.db"]),
		});
		const setService = (service: string, enabled: boolean) =>
			api(page, "PUT", `/applications/${appId}/auto-update/services/${service}`, { enabled });
		expect((await setService("db", true)).status).toBe(409);

		const disabled = await setService("web", false);
		expect(disabled.status).toBe(200);
		expect(disabled.body).toMatchObject({ autoUpdate: { disabledServices: ["db", "web"] } });
		const enabled = await setService("web", true);
		expect(enabled.status).toBe(200);
		expect(enabled.body).toMatchObject({ autoUpdate: { disabledServices: ["db"] } });
	});

	test("the global age input keeps the unit of the saved age", async ({ page }) => {
		const updated = await api(page, "PUT", "/admin/settings/release-age", {
			minimumSeconds: 36 * 60 * 60,
			allowedRegistries: [],
		});
		expect(updated.status).toBe(200);

		await gotoApp(page, "/admin/release-age");
		const age = page.getByLabel("Minimum age");
		await expect(age).toHaveValue("36");

		// A fraction of a day is shown as it is saved, not rounded.
		await page.getByLabel("Unit").click();
		await page.getByRole("option", { name: "days", exact: true }).click();
		await age.fill("0.5");
		await expect(age).toHaveValue("0.5");

		// Cancel goes back to the saved age in hours.
		await page.getByRole("button", { name: "Cancel" }).click();
		await expect(age).toHaveValue("36");
	});
});

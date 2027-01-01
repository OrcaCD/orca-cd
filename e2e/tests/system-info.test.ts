import { test, expect } from "@playwright/test";

const RELEASE_URL = "https://api.github.com/repos/OrcaCD/orca-cd/releases/latest";

for (const { version, status } of [
	{ version: "v1.2.3", status: "Up to date" },
	{ version: "v1.2.2", status: "Update available" },
]) {
	test(`${version} is compared with the latest release`, async ({ page }) => {
		await page.route("**/api/v1/admin/system-info", async (route) => {
			const response = await route.fetch();
			await route.fulfill({ json: { ...(await response.json()), version } });
		});
		await page.route(RELEASE_URL, (route) => route.fulfill({ json: { tag_name: "v1.2.3" } }));

		await page.goto("/admin/system-info");

		await expect(page.getByText(status, { exact: true })).toBeVisible();
		await expect(page.getByRole("link", { name: "Release notes" })).toHaveAttribute(
			"href",
			"https://github.com/OrcaCD/orca-cd/releases/tag/v1.2.3",
		);
	});
}

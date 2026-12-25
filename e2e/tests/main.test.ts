import { test, expect } from "@playwright/test";

test("Dashboard", async ({ page }) => {
	// Other tests add applications meanwhile
	await page.route("**/api/v1/applications", (route) => route.fulfill({ json: [] }));
	await page.goto("/");

	await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
	await expect(page.getByText("Get started")).toBeVisible();

	await page.goto("/applications");
	await expect(page.getByRole("heading", { name: "Applications", exact: true })).toBeVisible();
	await expect(page.getByText("No applications yet")).toBeVisible();
});

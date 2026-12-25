import { test, expect, type Page } from "@playwright/test";

const timestamp = "2026-10-25T12:34:56Z";
const resources = {
	applications: {
		id: "app",
		name: "Storefront",
		icon: "shopping-cart",
		agentId: "agent",
		agentName: "Production",
		repositoryId: "repo",
		repositoryName: "team/deploy",
		branch: "main",
		path: "compose.yaml",
		commit: "abc1234",
		syncStatus: "synced",
		healthStatus: "healthy",
		lastSyncedAt: timestamp,
	},
	agents: {
		id: "agent",
		name: "Production",
		icon: "server",
		status: "online",
		appsCount: 1,
		version: "1.2.3",
		versionStatus: "upToDate",
		dockerVersion: "29.0.0",
		allowedIps: [],
		update: {
			imageRef: null,
			availableVersion: null,
			manualReason: null,
			state: null,
			targetVersion: null,
			error: null,
			log: null,
			startedAt: null,
			finishedAt: null,
		},
	},
	repositories: {
		id: "repo",
		name: "team/deploy",
		url: "https://github.com/team/deploy",
		provider: "github",
		syncStatus: "success",
		syncType: "manual",
		appCount: 1,
		authMethod: "none",
		lastSyncedAt: timestamp,
	},
	notifications: {
		id: "alert",
		name: "On call",
		type: "webhook",
		enabled: true,
		status: "success",
		events: ["agent.offline", "application.deployment.failed"],
		allApplications: true,
		allAgents: true,
		allRepositories: false,
		applicationIds: [],
		agentIds: [],
		repositoryIds: [],
		createdAt: timestamp,
		updatedAt: timestamp,
	},
};

test.beforeEach(async ({ page }) => {
	for (const [path, resource] of Object.entries(resources)) {
		await page.route(`**/api/v1/${path}`, (route) => route.fulfill({ json: [resource] }));
	}
});

async function openActions(page: Page, name: string) {
	await page.getByRole("button", { name: `Actions for ${name}`, exact: true }).click();
	return page.getByRole("menu");
}

for (const [path, resource] of Object.entries(resources)) {
	test(`${path} share details and actions across grid and table`, async ({ page }) => {
		await page.goto(`/${path}`);
		const actions = {
			applications: ["Details", "Health", "History", "Settings"],
			agents: ["Details", "Settings", "Rotate token", "Delete"],
			repositories: ["Details", "Sync", "Settings", "Delete"],
			notifications: ["Details", "Edit", "Send Test", "Delete"],
		};
		for (const layout of ["Grid view", "Table view"]) {
			await page.getByLabel(layout, { exact: true }).click();
			if (layout === "Grid view") {
				await expect(page.getByRole("heading", { name: resource.name, exact: true })).toBeVisible();
			} else {
				await expect(page.getByRole("row").filter({ hasText: resource.name })).toBeVisible();
			}
			const menu = await openActions(page, resource.name);
			for (const action of actions[path as keyof typeof actions]) {
				await expect(menu.getByText(action, { exact: true })).toBeVisible();
			}
			const details = menu.getByText("Details", { exact: true });
			if (path === "applications" || path === "agents" || path === "repositories") {
				const href = `/${path}/${resource.id}`;
				await expect(details).toHaveAttribute("href", href);
				await page.keyboard.press("Escape");
				await expect(page.getByRole("link", { name: resource.name, exact: true })).toHaveAttribute(
					"href",
					href,
				);
			} else {
				await details.click();
				const dialog = page.getByRole("dialog", { name: resource.name });
				await expect(dialog).toContainText("Deployment failed");
				await page.keyboard.press("Escape");
				await expect(dialog).toBeHidden();
				await page.getByRole("button", { name: resource.name, exact: true }).click();
				await expect(dialog).toBeVisible();
				await page.keyboard.press("Escape");
				await expect(dialog).toBeHidden();
			}
		}
	});
}

test("view-only users can read notification details without editing", async ({ page }) => {
	await page.route("**/api/v1/auth/profile", (route) =>
		route.fulfill({
			json: {
				id: "reader",
				name: "Reader",
				email: "reader@example.com",
				isAdmin: false,
				roles: [],
				permissions: { notification: { all: ["read"], resources: {} } },
			},
		}),
	);
	await page.goto("/notifications");
	for (const layout of ["Grid view", "Table view"]) {
		await page.getByLabel(layout, { exact: true }).click();
		const menu = await openActions(page, resources.notifications.name);
		await expect(menu.getByText("Details")).toBeVisible();
		await expect(menu.getByText(/Edit|Send Test|Delete/)).toHaveCount(0);
		await page.keyboard.press("Escape");
		await expect(page.getByRole("switch")).toHaveCount(0);
	}
});

test("notification controls stay independent of the details trigger", async ({ page }) => {
	const notification = { ...resources.notifications };
	await page.route("**/api/v1/notifications", (route) => route.fulfill({ json: [notification] }));
	await page.route("**/api/v1/notifications/alert/enabled", (route) => {
		notification.enabled = route.request().postDataJSON().enabled;
		return route.fulfill({ json: notification });
	});
	await page.goto("/notifications");
	await page
		.getByLabel(/1 of \d+ events/)
		.first()
		.hover();
	await expect(page.locator('[data-slot="tooltip-content"]')).toContainText("Deployment failed");
	await page.getByRole("switch").click();
	await expect(page.getByRole("switch")).not.toBeChecked();
	await expect(page.getByRole("switch")).toBeEnabled();
	await expect(page.getByRole("dialog", { name: notification.name })).toHaveCount(0);
	await page.getByLabel("Table view").click();
	await expect(page.getByRole("switch")).not.toBeChecked();
	await page.getByRole("switch").click();
	await expect(page.getByRole("switch")).toBeChecked();
	await expect(page.getByRole("switch")).toBeEnabled();
	await expect(page.getByRole("dialog", { name: notification.name })).toHaveCount(0);
});

test("repository card sync and application links stay independent of details", async ({ page }) => {
	await page.route("**/api/v1/repositories/repo/sync", (route) => route.fulfill({ json: {} }));
	await page.goto("/repositories");
	await page.getByRole("button", { name: "Sync", exact: true }).click();
	await expect(page.getByText("Sync triggered")).toBeVisible();
	await expect(page).toHaveURL("/repositories");
	const appLink = page.getByRole("link", { name: "Storefront" });
	await expect(appLink).toHaveAttribute("href", "/applications/app");
	await appLink.click({ trial: true });
	await page.locator('[data-slot="card"]').click({ position: { x: 8, y: 8 } });
	await expect(page).toHaveURL(`/repositories/${resources.repositories.id}/details`);
});

test("small screens keep localized column options and actions in reach", async ({ page }) => {
	await page.setViewportSize({ width: 360, height: 800 });
	await page.addInitScript(() => localStorage.setItem("orca-locale", "de"));
	await page.goto("/repositories");
	await page.getByLabel("Tabellenansicht").click();
	const actions = page.getByRole("button", { name: "Aktionen für team/deploy" });
	await expect(actions).toBeInViewport();
	await page.getByRole("button", { name: "Spaltenoptionen" }).click();
	await page.getByRole("menuitemcheckbox", { name: "Auth-Methode" }).click();
	await page.keyboard.press("Escape");
	await expect(page.getByRole("columnheader", { name: "Auth-Methode" })).toBeVisible();
	await actions.click();
	await page.getByRole("menu").getByText("Details", { exact: true }).click();
	await expect(page).toHaveURL(`/repositories/${resources.repositories.id}/details`);
});

test("deleting an agent requires confirmation in both layouts", async ({ page }) => {
	await page.goto("/agents");
	for (const layout of ["Grid view", "Table view"]) {
		await page.getByLabel(layout, { exact: true }).click();
		const menu = await openActions(page, resources.agents.name);
		await menu.getByRole("button", { name: "Delete" }).click();
		const dialog = page.getByRole("dialog", { name: "Delete agent?" });
		await expect(dialog).toContainText(resources.agents.name);
		await dialog.getByRole("button", { name: "Cancel" }).click();
		await expect(dialog).toBeHidden();
		await expect(page.getByRole("link", { name: resources.agents.name })).toBeVisible();
	}
});

test("an agent status has the same color in the overview, the grid and the table", async ({
	page,
}) => {
	const agents = [
		{ name: "Reachable", status: "online" },
		{ name: "Unreachable", status: "offline" },
		{ name: "Broken Docker", status: "error" },
	].map((agent) => ({ ...resources.agents, ...agent, id: agent.status }));
	await page.route("**/api/v1/agents", (route) => route.fulfill({ json: agents }));

	const dotColors = async (container: string) => {
		const colors: string[] = [];
		for (const { name } of agents) {
			const dot = page
				.locator(container)
				.filter({ has: page.getByRole("link", { name, exact: true }) })
				.locator(".rounded-full:empty")
				.first();
			colors.push(await dot.evaluate((element) => getComputedStyle(element).backgroundColor));
		}
		return colors;
	};

	await page.goto("/");
	const overview = await dotColors("li");
	expect(new Set(overview).size).toBe(agents.length);

	await page.goto("/agents");
	await page.getByLabel("Grid view", { exact: true }).click();
	expect(await dotColors("[data-slot='card']")).toEqual(overview);
	await page.getByLabel("Table view", { exact: true }).click();
	expect(await dotColors("tr")).toEqual(overview);
});

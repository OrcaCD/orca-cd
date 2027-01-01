import { test, expect, type Page, type Request } from "@playwright/test";

const APP_ID = "service-actions-app";

function container(service: string, state: string, containerNumber = 1) {
	return {
		id: `${service.padEnd(12, "0")}${String(containerNumber).repeat(52)}`,
		name: `shop-${service}-${containerNumber}`,
		service,
		containerNumber,
		state,
		health: "healthy",
		healthRaw: "",
		healthFailingStreak: 0,
		image: `ghcr.io/example/${service}:1`,
		imageId: "sha256:0123456789abcdef",
		imageDigest: "",
		restartCount: 0,
		restartPolicy: "unless-stopped",
		exitCode: 0,
		oomKilled: false,
		error: "",
		logDriver: "json-file",
		cpuLimit: 0,
		createdAt: new Date().toISOString(),
		startedAt: new Date().toISOString(),
		finishedAt: null,
		ports: [],
		networks: [],
		mounts: [],
	};
}

async function mockApplication(page: Page, agentStatus = "online") {
	await page.route(`**/api/v1/applications/${APP_ID}`, (route) =>
		route.fulfill({
			json: {
				id: APP_ID,
				name: "Shop",
				icon: "",
				syncStatus: "synced",
				catchUpPending: false,
				healthStatus: "healthy",
				repositoryId: "service-actions-repository",
				repositoryName: "example/shop",
				repositoryUrl: "https://git.example.com/example/shop",
				repositorySyncType: "manual",
				branch: "main",
				commit: "",
				commitMessage: "",
				path: "compose.yml",
				additionalFilePaths: [],
				agentId: "service-actions-agent",
				agentName: "Service actions agent",
				agentStatus,
				createdAt: new Date().toISOString(),
				updatedAt: new Date().toISOString(),
				composeFile: "services: {}\n",
				imagePollEnabled: false,
				imagePollIntervalSeconds: 300,
				deleteOldImages: false,
				imageWebhookEnabled: false,
				currentDeploymentId: null,
				rolledBackAt: null,
				rolledBackCommit: null,
				rolledBackReason: null,
				autoSyncPaused: false,
				rollback: {
					enabled: false,
					onDeployFailure: false,
					onUnhealthy: false,
					healthTimeoutSeconds: 120,
					pauseAutoSync: false,
				},
				warnings: [],
				releaseAge: {
					minimumSeconds: null,
					allowedRegistries: [],
					serviceOverrides: {},
					exemptServices: [],
				},
				autoUpdate: { disabledServices: [] },
				managedSettings: [],
				composeSettingsEnabled: true,
				composeSettingsDisabledByHub: false,
			},
		}),
	);
}

async function mockContainers(page: Page, containers: unknown[]) {
	await page.route(`**/api/v1/applications/${APP_ID}/containers`, (route) =>
		route.fulfill({ json: { containers } }),
	);
}

/** Answers every service action and collects the requests. */
async function mockServiceActions(page: Page, response: { status: number; json: unknown }) {
	const requests: Request[] = [];
	await page.route(`**/api/v1/applications/${APP_ID}/services/*`, (route) => {
		requests.push(route.request());
		return route.fulfill(response);
	});
	return requests;
}

async function chooseAction(page: Page, action: RegExp) {
	await page.getByRole("button", { name: "Services", exact: true }).click();
	await page.getByRole("menuitem", { name: action }).click();
}

test("the services button sits left of a primary deploy button", async ({ page }) => {
	await mockApplication(page);
	await page.goto(`/applications/${APP_ID}/details`);

	const services = page.getByRole("button", { name: "Services", exact: true });
	const deploy = page.getByRole("button", { name: "Deploy", exact: true });
	await expect(services).toBeVisible();
	await expect(deploy).toHaveClass(/bg-primary/);
	await expect(page.getByRole("button", { name: "More deploy options" })).toHaveClass(/bg-primary/);
	await expect(services).not.toHaveClass(/bg-primary/);

	const servicesBox = await services.boundingBox();
	const deployBox = await deploy.boundingBox();
	expect(servicesBox!.x + servicesBox!.width).toBeLessThanOrEqual(deployBox!.x);
});

test("a single service runs the action without asking", async ({ page }) => {
	await mockApplication(page);
	await mockContainers(page, [container("app", "running")]);
	const requests = await mockServiceActions(page, {
		status: 200,
		json: { message: "services restarted" },
	});
	await page.goto(`/applications/${APP_ID}/details`);

	await chooseAction(page, /^Restart/);

	await expect(page.getByText("Services restarted")).toBeVisible();
	await expect(page.getByRole("dialog", { name: "Restart services" })).toHaveCount(0);
	expect(requests).toHaveLength(1);
	expect(requests[0].url()).toMatch(new RegExp(`/applications/${APP_ID}/services/restart$`));
	expect(requests[0].postDataJSON()).toEqual({ services: ["app"] });
});

test("several services ask which ones to act on", async ({ page }) => {
	await mockApplication(page);
	await mockContainers(page, [
		container("api", "running"),
		container("worker", "running"),
		container("db", "exited"),
	]);
	const requests = await mockServiceActions(page, {
		status: 200,
		json: { message: "services stopped" },
	});
	await page.goto(`/applications/${APP_ID}/details`);

	await chooseAction(page, /^Stop/);

	const dialog = page.getByRole("dialog", { name: "Stop services" });
	await expect(dialog.getByRole("heading", { name: "Stop services" })).toBeVisible();
	for (const service of ["api", "worker", "db"]) {
		await expect(dialog.getByRole("row").filter({ hasText: service })).toBeVisible();
	}
	await expect(dialog.getByRole("row").filter({ hasText: "db" })).toContainText("Exited");
	const confirm = dialog.getByRole("button", { name: "Stop", exact: true });
	await expect(confirm).toBeDisabled();

	await dialog.getByRole("checkbox", { name: "Select api" }).click();
	await dialog.getByRole("checkbox", { name: "Select worker" }).click();
	await confirm.click();

	await expect(page.getByText("Services stopped")).toBeVisible();
	await expect(dialog).toHaveCount(0);
	expect(requests).toHaveLength(1);
	expect(requests[0].url()).toMatch(new RegExp(`/applications/${APP_ID}/services/stop$`));
	expect(requests[0].postDataJSON()).toEqual({ services: ["api", "worker"] });
});

test("a scaled service shows its stopped replica", async ({ page }) => {
	await mockApplication(page);
	await mockContainers(page, [
		container("api", "running", 1),
		container("api", "exited", 2),
		container("api", "running", 3),
		container("db", "running"),
	]);
	await page.goto(`/applications/${APP_ID}/details`);

	await chooseAction(page, /^Start/);

	const rows = page.getByRole("dialog", { name: "Start services" }).getByRole("row");
	await expect(rows.filter({ hasText: "api" })).toHaveCount(1);
	await expect(rows.filter({ hasText: "api" })).toContainText("Exited");
	await expect(rows.filter({ hasText: "db" })).toContainText("Running");
});

test("select all picks every service and cancel sends nothing", async ({ page }) => {
	await mockApplication(page);
	await mockContainers(page, [container("api", "exited"), container("db", "exited")]);
	const requests = await mockServiceActions(page, {
		status: 200,
		json: { message: "services started" },
	});
	await page.goto(`/applications/${APP_ID}/details`);

	await chooseAction(page, /^Start/);
	const dialog = page.getByRole("dialog");
	await dialog.getByRole("checkbox", { name: "Select all services" }).click();
	await expect(dialog.getByRole("checkbox", { name: "Select api" })).toBeChecked();
	await expect(dialog.getByRole("checkbox", { name: "Select db" })).toBeChecked();
	await dialog.getByRole("button", { name: "Cancel" }).click();
	await expect(dialog).toHaveCount(0);
	expect(requests).toHaveLength(0);

	await chooseAction(page, /^Start/);
	await dialog.getByRole("checkbox", { name: "Select all services" }).click();
	await dialog.getByRole("button", { name: "Start", exact: true }).click();

	await expect(page.getByText("Services started")).toBeVisible();
	expect(requests).toHaveLength(1);
	expect(requests[0].postDataJSON()).toEqual({ services: ["api", "db"] });
});

test("shows why the action failed", async ({ page }) => {
	await mockApplication(page);
	await mockContainers(page, [container("app", "running")]);
	await mockServiceActions(page, {
		status: 502,
		json: { error: "Compose project billing already exists and is not managed by OrcaCD" },
	});
	await page.goto(`/applications/${APP_ID}/details`);

	await chooseAction(page, /^Stop/);

	await expect(
		page.getByText("Compose project billing already exists and is not managed by OrcaCD"),
	).toBeVisible();
});

test("is unavailable while the agent is offline", async ({ page }) => {
	await mockApplication(page, "offline");
	await page.goto(`/applications/${APP_ID}/details`);

	const services = page.getByRole("button", { name: "Services", exact: true });
	await expect(services).toBeDisabled();
	await expect(services).toHaveAttribute("title", /agent is offline/);
});

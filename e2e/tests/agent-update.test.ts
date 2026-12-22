import { test, expect, type BrowserContext, type Page } from "@playwright/test";
import {
	UPDATE_HUB_VERSION as NEW_VERSION,
	UPDATE_NETWORK,
	UPDATE_OLD_AGENT_VERSION as OLD_VERSION,
	UPDATE_REGISTRY_HOST,
	UPDATE_URL,
} from "./const.ts";
import {
	AGENT_ALIAS,
	AGENT_EXTRA_HOST,
	AGENT_HOSTNAME,
	AGENT_IP,
	ANONYMOUS_VOLUME_PATH,
	agentConfig,
	agentContainerId,
	agentImageId,
	agentUpdateSupported,
	cleanup,
	composeUp,
	ensureImages,
	imageRef,
	pushAgent,
	printDiagnostics,
	pushBrokenAgent,
	registerAdmin,
	startAgent,
	startHub,
	startRegistry,
	updaterExists,
	writeProject,
} from "./helpers/agent-update.ts";
import { api } from "./helpers/api.ts";

interface ApiUpdateAgent {
	id: string;
	name: string;
	status: string;
	version: string;
	authToken?: string;
	update: {
		imageRef: string | null;
		availableVersion: string | null;
		manualReason: string | null;
		state: string | null;
		targetVersion: string | null;
		error: string | null;
		startedAt: string | null;
	};
}

const AGENT_NAME = "E2E Update Agent";

test.describe.configure({ mode: "serial" });
test.skip(!agentUpdateSupported, "the updater needs the Compose files on the Docker host");

let context: BrowserContext;
let page: Page;
let authToken = "";
let agentId = "";

async function getAgent() {
	const response = await api(page, "GET", `/agents/${agentId}`, undefined, UPDATE_URL);
	expect(response.status).toBe(200);
	return response.body as ApiUpdateAgent;
}

async function waitForAgent(version: string) {
	await expect
		.poll(
			async () => {
				const agent = await getAgent();
				return `${agent.status} ${agent.version}`;
			},
			{ timeout: 120_000, intervals: [1_000] },
		)
		.toBe(`online ${version}`);
}

async function waitForOffer() {
	await expect
		.poll(async () => (await getAgent()).update.availableVersion, { timeout: 30_000 })
		.toBe(NEW_VERSION);
}

async function openUpdateDialog() {
	await page.goto("/agents");
	const card = page.locator("[data-slot='card']", { hasText: AGENT_NAME });
	await card.getByRole("button", { name: /Update available|Updating/ }).click();
	const dialog = page.getByRole("dialog");
	await expect(dialog.getByRole("heading", { name: `Update agent “${AGENT_NAME}”` })).toBeVisible();
	return dialog;
}

async function waitForFinishedUpdate(previousStartedAt: string | null, timeout: number) {
	await expect
		.poll(
			async () => {
				const { update } = await getAgent();
				const finished = update.state === "succeeded" || update.state === "failed";
				return finished && update.startedAt !== previousStartedAt ? update.state : "running";
			},
			{ timeout, intervals: [2_000] },
		)
		.not.toBe("running");
	return (await getAgent()).update;
}

test.beforeAll(async ({ browser }) => {
	test.setTimeout(20 * 60_000);
	cleanup();
	ensureImages();
	await startRegistry();
	await startHub();

	context = await browser.newContext({ baseURL: UPDATE_URL });
	page = await context.newPage();
	await registerAdmin(page);

	const created = await api(
		page,
		"POST",
		"/agents",
		{ name: AGENT_NAME, icon: "server" },
		UPDATE_URL,
	);
	expect(created.status).toBe(201);
	authToken = created.body.authToken;
	agentId = created.body.id;

	pushAgent(OLD_VERSION, "latest");
	writeProject({ authToken, tag: "latest" });
	startAgent();
	await waitForAgent(OLD_VERSION);
});

// Playwright requires the destructuring pattern for its first argument
// oxlint-disable-next-line no-empty-pattern
test.afterEach(({}, testInfo) => {
	if (testInfo.status !== testInfo.expectedStatus) {
		printDiagnostics(testInfo.title);
	}
});

test.afterAll(async () => {
	await context?.close();
	cleanup();
});

test("offers the update with the image of the agent", async () => {
	await waitForOffer();
	const { update } = await getAgent();
	expect(update.imageRef).toBe(imageRef("latest"));
	expect(update.manualReason).toBeNull();
	expect(update.state).toBeNull();

	const dialog = await openUpdateDialog();
	await expect(dialog.getByText(imageRef("latest"))).toBeVisible();
	await expect(dialog.getByText("The agent disconnects briefly during the update.")).toBeVisible();
	await expect(dialog.getByRole("button", { name: `Update to ${NEW_VERSION}` })).toBeEnabled();
});

test("a pinned tag shows manual instructions", async () => {
	pushAgent(OLD_VERSION);
	writeProject({ authToken, tag: OLD_VERSION });
	startAgent();
	await waitForAgent(OLD_VERSION);
	await waitForOffer();

	const dialog = await openUpdateDialog();
	await expect(dialog.getByText("Update manually")).toBeVisible();
	await expect(dialog.getByText(`image: ${imageRef(NEW_VERSION)}`)).toBeVisible();
	await expect(dialog.getByText("docker compose up -d")).toBeVisible();
	await expect(dialog.getByRole("button", { name: `Update to ${NEW_VERSION}` })).toHaveCount(0);

	const refused = await api(page, "POST", `/agents/${agentId}/upgrade`, undefined, UPDATE_URL);
	expect(refused.status).toBe(409);

	writeProject({ authToken, tag: "latest" });
	pushAgent(OLD_VERSION, "latest");
	startAgent();
	await waitForAgent(OLD_VERSION);
});

let configBefore: ReturnType<typeof agentConfig>;
let containerBefore = "";
let imageBefore = "";

test("the agent has the settings an update has to keep", async () => {
	await waitForOffer();
	containerBefore = agentContainerId();
	imageBefore = agentImageId(containerBefore);
	configBefore = agentConfig(containerBefore);

	expect(configBefore.hostConfig.RestartPolicy.Name).toBe("unless-stopped");
	expect(configBefore.hostConfig.ExtraHosts).toContain(AGENT_EXTRA_HOST);
	expect(configBefore.hostConfig.SecurityOpt).toContain("no-new-privileges:true");
	expect(configBefore.hostConfig.CapDrop).toContain("ALL");
	expect(configBefore.config.User).toBe("0:0");
	expect(configBefore.config.Hostname).toBe(AGENT_HOSTNAME);
	expect(configBefore.config.StopTimeout).toBe(7);
	expect(configBefore.config.Labels["e2e.marker"]).toBe("kept");
	expect(configBefore.config.Env).toContain("E2E_MARKER=kept");

	const anonymous = configBefore.mounts.find(
		(mount: { Destination: string }) => mount.Destination === ANONYMOUS_VOLUME_PATH,
	);
	expect(anonymous?.Type).toBe("volume");
	expect(anonymous?.Name).toMatch(/^[0-9a-f]{64}$/);
	expect(
		configBefore.mounts.some(
			(mount: { Destination: string }) => mount.Destination === "/deployments",
		),
	).toBe(true);

	const network = configBefore.networks[UPDATE_NETWORK];
	expect(network.aliases).toContain(AGENT_ALIAS);
	expect(network.ipam.IPv4Address).toBe(AGENT_IP);

	expect(configBefore.dockerConfig).toContain(UPDATE_REGISTRY_HOST);
});

test("a failed pull leaves the old agent running", async () => {
	test.setTimeout(3 * 60_000);
	const previous = (await getAgent()).update.startedAt;

	const dialog = await openUpdateDialog();
	await dialog.getByRole("button", { name: `Update to ${NEW_VERSION}` }).click();

	await expect(dialog.getByText(`Update to ${NEW_VERSION} failed`)).toBeVisible({
		timeout: 60_000,
	});
	const update = await waitForFinishedUpdate(previous, 60_000);
	expect(update.state).toBe("failed");
	expect(update.error).toBeTruthy();

	expect((await getAgent()).status).toBe("online");
	expect(agentContainerId()).toBe(containerBefore);
	expect(agentConfig(containerBefore)).toEqual(configBefore);
	expect(updaterExists()).toBe(false);
	await expect(dialog.getByRole("button", { name: "Try again" })).toBeEnabled();
});

test("a broken new image rolls back", async () => {
	test.setTimeout(8 * 60_000);
	pushBrokenAgent();
	const previous = (await getAgent()).update.startedAt;

	const dialog = await openUpdateDialog();
	await dialog.getByRole("button", { name: "Try again" }).click();

	const update = await waitForFinishedUpdate(previous, 6 * 60_000);
	expect(update.state).toBe("failed");
	expect(update.error).toBeTruthy();

	await waitForAgent(OLD_VERSION);
	await expect.poll(updaterExists, { timeout: 60_000 }).toBe(false);
	const rolledBack = agentContainerId();
	expect(agentImageId(rolledBack)).toBe(imageBefore);
	expect(agentConfig(rolledBack)).toEqual(configBefore);
	await expect(dialog.getByText(`Update to ${NEW_VERSION} failed`)).toBeVisible();
});

test("updates the agent and keeps its configuration", async () => {
	test.setTimeout(8 * 60_000);
	pushAgent(NEW_VERSION);
	const previous = (await getAgent()).update.startedAt;
	const containerBeforeUpdate = agentContainerId();

	const dialog = await openUpdateDialog();
	await dialog.getByRole("button", { name: "Try again" }).click();

	await expect(dialog.getByText(`${AGENT_NAME} is now on ${NEW_VERSION}`)).toBeVisible({
		timeout: 5 * 60_000,
	});
	const update = await waitForFinishedUpdate(previous, 60_000);
	expect(update.state).toBe("succeeded");
	expect(update.error).toBeNull();
	await waitForAgent(NEW_VERSION);

	const agent = await getAgent();
	expect(agent.id).toBe(agentId);
	expect(agent.update.availableVersion).toBeNull();

	const containerAfter = agentContainerId();
	expect(containerAfter).not.toBe(containerBeforeUpdate);
	expect(agentImageId(containerAfter)).not.toBe(imageBefore);
	expect(agentConfig(containerAfter)).toEqual(configBefore);
	await expect.poll(updaterExists, { timeout: 60_000 }).toBe(false);

	// A Compose CLI of another version hashes the service differently than the one inside
	// the updater and recreates the container once, so only the result is compared
	composeUp();
	await waitForAgent(NEW_VERSION);
	expect(agentConfig(agentContainerId())).toEqual(configBefore);

	await page.goto("/agents");
	const card = page.locator("[data-slot='card']", { hasText: AGENT_NAME });
	await expect(card.getByText(NEW_VERSION)).toBeVisible();
	await expect(card.getByRole("button", { name: /Update available/ })).toHaveCount(0);
});

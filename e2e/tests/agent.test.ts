import { test, expect, type Browser, type Page } from "@playwright/test";
import { APP_URL, HUB_WS_URL } from "./const.ts";
import { api } from "./helpers/api.ts";
import { gotoApp } from "./helpers/navigation.ts";
import { newAuthenticatedContext } from "./helpers/setup.ts";
import { cleanup, createActiveUser } from "./helpers/users.ts";
import {
	agentHealthcheck,
	agentLogs,
	agentState,
	duplicateAgentLogs,
	removeDuplicateAgent,
	restartHub,
	runAgentCli,
	startAgent,
	startDuplicateAgent,
	stopAgent,
	stopAgentInBackground,
} from "./helpers/agent-container.ts";

interface ApiAgent {
	id: string;
	name: string;
	status: string;
	allowedIps: string[];
}

const AGENT_NAME = "E2E Agent";

test.describe.configure({ mode: "serial" });

let authToken = "";
let agentId = "";

async function listAgents(page: Page) {
	if (!page.url().startsWith(APP_URL)) {
		await page.goto("/agents");
	}
	const { ok, body } = await page.evaluate(async () => {
		const response = await fetch("/api/v1/agents");
		return { ok: response.ok, body: await response.json() };
	});
	expect(ok).toBeTruthy();
	return body as ApiAgent[];
}

async function agentStatus(page: Page) {
	return (await listAgents(page)).find((agent) => agent.id === agentId)?.status;
}

function agentCard(page: Page) {
	return page.locator("[data-slot='card']", { hasText: AGENT_NAME });
}

// Reloads and retries instead of waiting once, the page can be rendered before the hub is fully back
async function openAgentCard(page: Page) {
	await expect(async () => {
		await page.goto("/agents");
		await expect(agentCard(page)).toBeVisible({ timeout: 5_000 });
	}).toPass({ timeout: 30_000 });
}

async function expectBadge(page: Page, label: "Online" | "Offline") {
	await expect(async () => {
		await page.goto("/agents");
		await expect(agentCard(page).getByText(label, { exact: true })).toBeVisible({
			timeout: 5_000,
		});
	}).toPass({ timeout: 30_000 });
}

// A retried serial group starts over with the state of the failed attempt still in place
async function removeLeftovers(browser: Browser) {
	removeDuplicateAgent();
	stopAgent();
	authToken = "";
	agentId = "";

	const context = await newAuthenticatedContext(browser);
	try {
		const page = await context.newPage();
		for (const agent of await listAgents(page)) {
			await api(page, "DELETE", `/agents/${agent.id}`);
		}
	} finally {
		await context.close();
	}
}

test.beforeAll(async ({ browser }) => {
	await removeLeftovers(browser);
});

test.afterAll(async ({ browser }) => {
	await removeLeftovers(browser);
});

test.describe("Agent CLI", () => {
	test("version, --version and -v print the build version", () => {
		const version = runAgentCli(["version"]);
		expect(version.status, version.stderr).toBe(0);
		expect(version.stdout).toMatch(/^\S+ \(commit: \S+, built: \S+\)$/);

		for (const flag of ["--version", "-v"]) {
			const res = runAgentCli([flag]);
			expect(res.status, flag).toBe(0);
			expect(res.stdout, flag).toBe(version.stdout);
		}
	});

	test("--help and -h list the available commands", () => {
		for (const flag of ["--help", "-h"]) {
			const res = runAgentCli([flag]);
			expect(res.status, flag).toBe(0);
			expect(res.stdout, flag).toContain("Orca Agent");
			expect(res.stdout, flag).toContain("healthcheck");
			expect(res.stdout, flag).toContain("version");
		}
	});

	test("healthcheck fails with invalid configuration", () => {
		const res = runAgentCli(["healthcheck"]);
		expect(res.status).toBe(1);
		expect(res.stderr).toContain("invalid configuration");
	});
});

test.describe("Agent with invalid configuration", () => {
	test("missing HUB_URL and AUTH_TOKEN", async ({ page }) => {
		startAgent({});

		await expect.poll(agentLogs, { timeout: 30_000 }).toContain("HUB_URL is not set");
		// Fatal config errors keep the container alive so the error stays visible
		expect(agentState().status).toBe("running");
		expect(agentHealthcheck()).toBe(false);
		expect(await listAgents(page)).toHaveLength(0);
	});

	test("malformed AUTH_TOKEN", async ({ page }) => {
		startAgent({ hubUrl: HUB_WS_URL, authToken: "not-a-valid-token" });

		await expect.poll(agentLogs, { timeout: 30_000 }).toContain("AUTH_TOKEN:");
		expect(agentState().status).toBe("running");
		expect(await listAgents(page)).toHaveLength(0);
	});

	test("unsupported HUB_URL scheme", async () => {
		startAgent({ hubUrl: "ftp://hub:8080", authToken: "not-a-valid-token" });

		await expect.poll(() => agentState().status, { timeout: 30_000 }).toBe("exited");
		expect(agentState().exitCode).toBe(1);
	});
});

test.describe("Agent setup", () => {
	test("first agent setup survives creation from the empty state", async ({ page }) => {
		await gotoApp(page, "/agents");

		const emptyState = page.getByRole("heading", { name: "No agents yet" }).locator("..");
		const emptyTrigger = emptyState.getByRole("button", { name: "Add Agent" });
		await expect(emptyTrigger).toHaveAttribute("aria-haspopup", "dialog");
		await emptyTrigger.click();
		const dialog = page.getByRole("dialog");
		await dialog.getByRole("textbox", { name: "Name" }).fill(AGENT_NAME);
		await dialog.getByRole("button", { name: "Add Agent" }).click();

		const setup = page.getByRole("dialog", { name: `Connect agent “${AGENT_NAME}”` });
		await expect(
			setup.getByText(`Waiting for the first connection from ${AGENT_NAME}`),
		).toBeVisible();

		// The SSE update removes the empty state; the one-time setup must remain mounted.
		await expect(agentCard(page)).toBeVisible();
		await expect(emptyState).toHaveCount(0);
		await expect
			.poll(() => setup.evaluate((element) => element.contains(document.activeElement)))
			.toBe(true);
		const compose = await setup.locator("pre").innerText();
		expect(compose).toContain(`HUB_URL: ${APP_URL}`);
		expect(compose).toMatch(/image: ghcr\.io\/orcacd\/agent:\S+/);
		expect(compose).toMatch(/cap_drop:\s+- ALL/);
		expect(compose).not.toMatch(/^\s*cap_add:/m);
		expect(compose).not.toContain("DAC_READ_SEARCH");
		authToken = compose.match(/AUTH_TOKEN: (\S+)/)?.[1] ?? "";
		expect(authToken).not.toBe("");
		await setup.getByRole("button", { name: "Close" }).click();
		await expect(page.getByRole("button", { name: "Add Agent" })).toBeFocused();

		const agents = await listAgents(page);
		expect(agents).toHaveLength(1);
		agentId = agents[0].id;

		await expect(agentCard(page)).toBeVisible();
		await expectBadge(page, "Offline");
	});

	test("stays offline when the hub is unreachable", async ({ page }) => {
		const standaloneHealth = runAgentCli(["healthcheck"], {
			HUB_URL: HUB_WS_URL,
			AUTH_TOKEN: authToken,
		});
		expect(standaloneHealth.status).toBe(1);
		expect(standaloneHealth.stderr).toContain("health check failed");

		startAgent({ hubUrl: "ws://does-not-exist:8080/api/v1/ws", authToken });

		await expect.poll(agentLogs, { timeout: 30_000 }).toContain("connection failed, retrying");
		expect(await agentStatus(page)).toBe("offline");
	});

	test("connects with the correct configuration", async ({ page }) => {
		startAgent({ hubUrl: HUB_WS_URL, authToken });

		await expect.poll(() => agentStatus(page), { timeout: 30_000 }).toBe("online");
		expect(agentLogs()).toContain("connected to hub");
		await expect.poll(agentHealthcheck, { timeout: 30_000 }).toBe(true);
		await expectBadge(page, "Online");
	});

	test("goes offline right away when the agent stops", async ({ page }) => {
		await openAgentCard(page);
		await expect(agentCard(page).getByText("Online", { exact: true })).toBeVisible();

		const stopped = stopAgentInBackground();

		// No reload: the badge flips through the SSE update. A closed socket is noticed
		// immediately, the hub's 90s read deadline would be far outside this timeout.
		await expect(agentCard(page).getByText("Offline", { exact: true })).toBeVisible({
			timeout: 10_000,
		});
		await stopped;

		expect(await agentStatus(page)).toBe("offline");
		await expectBadge(page, "Offline");
	});
});

test.describe("Agent token rotation", () => {
	test("rotated token replaces the old one", async ({ page }) => {
		const oldToken = authToken;

		await openAgentCard(page);
		await agentCard(page)
			.getByRole("button", { name: `Actions for ${AGENT_NAME}` })
			.click();

		await page.getByRole("menu").getByRole("menuitem", { name: "Rotate token" }).click();
		await expect(page).toHaveURL(new RegExp(`/agents/${agentId}/settings/token$`));
		await page.getByRole("button", { name: "Rotate token" }).click();
		await page.getByRole("dialog").getByRole("button", { name: "Rotate token" }).click();

		const token = page.locator(`#agent-auth-token-${agentId}`);
		await expect(token).toBeVisible();
		authToken = await token.inputValue();
		expect(authToken).not.toBe(oldToken);
		await page.getByRole("button", { name: "Done" }).click();
		await expect(token).toHaveCount(0);

		// The hub rejects the old token and the agent aborts
		startAgent({ hubUrl: HUB_WS_URL, authToken: oldToken });
		await expect.poll(() => agentState().status, { timeout: 30_000 }).toBe("exited");
		expect(agentState().exitCode).toBe(1);
		expect(agentLogs()).toContain("unauthorized");
		expect(await agentStatus(page)).toBe("offline");

		startAgent({ hubUrl: HUB_WS_URL, authToken });
		await expect.poll(() => agentStatus(page), { timeout: 30_000 }).toBe("online");
	});
});

test.describe("Agent allowed IPs", () => {
	async function openSettings(page: Page) {
		await openAgentCard(page);
		await agentCard(page)
			.getByRole("button", { name: `Actions for ${AGENT_NAME}` })
			.click();
		await page.getByRole("menu").getByRole("menuitem", { name: "Settings" }).click();
		await expect(page).toHaveURL(new RegExp(`/agents/${agentId}/settings/general$`));
		const form = page.locator("form").filter({ has: page.getByRole("textbox", { name: "Name" }) });
		await expect(form.getByRole("textbox", { name: "Name" })).toHaveValue(AGENT_NAME);
		return form;
	}

	test("rejects invalid entries on the settings page", async ({ page }) => {
		const form = await openSettings(page);
		await form.getByRole("textbox", { name: "Allowed IPs" }).fill("192.0.2.1\nnot-an-ip");
		await form.getByRole("button", { name: "Save Changes" }).click();

		await expect(
			form.getByText('"not-an-ip" is not a valid IP address or CIDR range'),
		).toBeVisible();
		await form.getByRole("button", { name: "Cancel" }).click();
		await expect(form.getByRole("textbox", { name: "Allowed IPs" })).toHaveValue("");

		const agent = (await listAgents(page)).find((entry) => entry.id === agentId);
		expect(agent?.allowedIps).toEqual([]);
	});

	test("disconnects the agent and refuses its reconnects when its IP is not allowed", async ({
		page,
	}) => {
		const form = await openSettings(page);
		await form.getByRole("textbox", { name: "Allowed IPs" }).fill("192.0.2.1, 198.51.100.0/24");
		await form.getByRole("button", { name: "Save Changes" }).click();
		await expect(page.getByText("Agent updated")).toBeVisible();

		const agent = (await listAgents(page)).find((entry) => entry.id === agentId);
		expect(agent?.allowedIps).toEqual(["192.0.2.1", "198.51.100.0/24"]);

		await expect.poll(() => agentStatus(page), { timeout: 30_000 }).toBe("offline");
		await expect.poll(agentLogs, { timeout: 30_000 }).toContain("disconnected from hub");

		const rejectedAttempts = () => (agentLogs().match(/not in its allowed IPs list/g) ?? []).length;
		await expect.poll(rejectedAttempts, { timeout: 30_000 }).toBeGreaterThanOrEqual(3);
		expect(agentLogs()).toContain("bad handshake");
		expect(agentState().status).toBe("running");
		expect(await agentStatus(page)).toBe("offline");
	});

	test("reconnects once the allowed IPs are cleared", async ({ page }) => {
		const form = await openSettings(page);
		await form.getByRole("textbox", { name: "Allowed IPs" }).fill("");
		await form.getByRole("button", { name: "Save Changes" }).click();
		await expect(page.getByText("Agent updated")).toBeVisible();

		const agent = (await listAgents(page)).find((entry) => entry.id === agentId);
		expect(agent?.allowedIps).toEqual([]);
		await expect.poll(() => agentStatus(page), { timeout: 60_000 }).toBe("online");
	});
});

// The agent is online with the rotated token from here on
test.describe("Agent resilience", () => {
	test("reconnects after the hub restarts", async ({ page }) => {
		await restartHub();

		await expect.poll(agentLogs, { timeout: 30_000 }).toContain("reconnecting");
		await expect.poll(() => agentStatus(page), { timeout: 60_000 }).toBe("online");
		await expectBadge(page, "Online");
		await expect.poll(agentHealthcheck, { timeout: 30_000 }).toBe(true);
	});

	test("a second connection with the same token is rejected", async ({ page }) => {
		startDuplicateAgent({ hubUrl: HUB_WS_URL, authToken });

		await expect.poll(duplicateAgentLogs, { timeout: 30_000 }).toContain("already connected");
		expect(duplicateAgentLogs()).toContain("bad handshake");
		// The duplicate keeps retrying, the original connection is not affected
		expect(await agentStatus(page)).toBe("online");
		expect(agentState().status).toBe("running");

		removeDuplicateAgent();
		expect(await agentStatus(page)).toBe("online");
	});
});

test.describe("Agent details and logs", () => {
	test("opens from both Agents views and streams live logs from the agent container", async ({
		page,
	}) => {
		await expect.poll(() => agentStatus(page), { timeout: 30_000 }).toBe("online");
		await openAgentCard(page);

		await page.getByRole("link", { name: AGENT_NAME }).click();
		await expect(page).toHaveURL(new RegExp(`/agents/${agentId}/details$`));
		await expect(page.getByRole("heading", { name: AGENT_NAME })).toBeVisible();

		const logs = page.getByRole("log", { name: "Logs" });
		await expect(logs).toContainText("connected to hub", { timeout: 30_000 });

		const filter = page.getByRole("searchbox", { name: "Filter logs" });
		await filter.fill("connected to hub");
		await expect(logs).toContainText("connected to hub");
		await filter.press("Escape");

		// Navigate back and open the same agent from the table view
		await gotoApp(page, "/agents");
		const layoutToggle = page.locator("[data-slot='toggle-group-item']");
		await layoutToggle.nth(1).click();
		const row = page.getByRole("row", { name: new RegExp(AGENT_NAME) });
		await expect(row).toBeVisible();
		await row.getByRole("link", { name: AGENT_NAME }).click();
		await expect(page).toHaveURL(new RegExp(`/agents/${agentId}/details$`));
		await expect(logs).toContainText("connected to hub", { timeout: 30_000 });

		// Restore grid layout for subsequent tests
		await gotoApp(page, "/agents");
		await layoutToggle.nth(0).click();
	});

	test("requires the agent:inspect permission to stream logs", async ({ page, browser }) => {
		const user = await createActiveUser(page, browser);
		const logRequests: string[] = [];
		user.page.on("request", (request) => {
			if (request.url().includes(`/agents/${agentId}/logs/stream`)) {
				logRequests.push(request.url());
			}
		});

		try {
			await gotoApp(user.page, `/agents/${agentId}`);
			await expect(user.page.getByRole("heading", { name: AGENT_NAME })).toBeVisible();
			await expect(
				user.page.getByText("You don't have permission to view the logs of this agent"),
			).toBeVisible();
			expect(logRequests).toEqual([]);
		} finally {
			await cleanup(page);
		}
	});

	test("explains offline, outdated, and unreadable log states", async ({ page }) => {
		const baseAgent = {
			id: agentId,
			icon: "server",
			name: AGENT_NAME,
			status: "online",
			appsCount: 0,
			lastSeen: new Date().toISOString(),
			version: "v0.10.0",
			dockerVersion: "28.3.2",
			versionStatus: "upToDate",
			capabilities: ["container-monitoring", "agent-logs"],
			allowedIps: [],
			lastIp: "127.0.0.1",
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
			createdAt: new Date().toISOString(),
			updatedAt: new Date().toISOString(),
		};

		// Offline: points the operator to the Docker host
		await page.route(`**/api/v1/agents/${agentId}`, (route) =>
			route.fulfill({ json: { ...baseAgent, status: "offline", capabilities: [] } }),
		);
		await page.goto(`/agents/${agentId}`);
		await expect(page.getByText("Agent is offline")).toBeVisible();
		await expect(page.getByText("Docker host", { exact: false })).toBeVisible();

		// Outdated: connected without the agent-logs capability
		await page.unroute(`**/api/v1/agents/${agentId}`);
		await page.route(`**/api/v1/agents/${agentId}`, (route) =>
			route.fulfill({
				json: { ...baseAgent, status: "online", capabilities: ["container-monitoring"] },
			}),
		);
		await page.goto(`/agents/${agentId}`);
		await expect(page.getByText("Agent update required")).toBeVisible();

		// Unreadable: connected with capability, but stream ends as unavailable
		await page.unroute(`**/api/v1/agents/${agentId}`);
		await page.route(`**/api/v1/agents/${agentId}`, (route) => route.fulfill({ json: baseAgent }));
		await page.route(`**/api/v1/agents/${agentId}/logs/stream*`, (route) =>
			route.fulfill({
				status: 200,
				contentType: "text/event-stream",
				body: `event: end\ndata: ${JSON.stringify({
					reason: "unavailable",
					error: "Agent is not running in a Docker container",
				})}\n\n`,
			}),
		);
		await page.goto(`/agents/${agentId}`);
		await expect(page.getByText("Agent logs unavailable")).toBeVisible();
		await expect(page.getByText("Agent is not running in a Docker container")).toBeVisible();
	});
});

test.describe("Agent deletion", () => {
	test("agent stops when it is deleted in the UI", async ({ page }) => {
		await expect.poll(() => agentStatus(page), { timeout: 30_000 }).toBe("online");
		await openAgentCard(page);
		await agentCard(page)
			.getByRole("button", { name: `Actions for ${AGENT_NAME}` })
			.click();
		await page.getByRole("menu").getByRole("button", { name: "Delete" }).click();
		await page.getByRole("dialog").getByRole("button", { name: "Proceed" }).click();

		await expect(agentCard(page)).toHaveCount(0);
		expect(await listAgents(page)).toHaveLength(0);

		// The hub drops the connection, the reconnect is rejected as the token is no longer valid
		await expect.poll(() => agentState().status, { timeout: 60_000 }).toBe("exited");
		expect(agentState().exitCode).toBe(1);
		expect(agentLogs()).toContain("unauthorized");
	});
});

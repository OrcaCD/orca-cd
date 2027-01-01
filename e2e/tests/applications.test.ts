import { test, expect, request as pwRequest, type Locator, type Page } from "@playwright/test";
import { APP_URL, HUB_WS_URL } from "./const.ts";
import { startAgent, stopAgent } from "./helpers/agent-container.ts";
import { api, listRepositories, seedRepository, type ApiRepository } from "./helpers/api.ts";
import { createApiTokenInUi, deleteApiTokens, tokenClient } from "./helpers/api-tokens.ts";
import {
	appContainers,
	BUSYBOX_IMAGE,
	composeProject,
	containerImageId,
	containerMounts,
	createLocalImage,
	deployedComposeFile,
	deploymentDirExists,
	execInContainer,
	inspectContainer,
	logFromContainer,
	projectContainers,
	pullImage,
	removeApplicationContainers,
	removeImages,
	removeVolumes,
	runWithAgentVolumes,
	startContainer,
	stopContainer,
} from "./helpers/docker.ts";
import { loggedLines, openEventStream, type EventStreamHandle } from "./helpers/event-stream.ts";
import { commit, requireToken } from "./helpers/gitea-mock.ts";
import { gotoApp } from "./helpers/navigation.ts";
import {
	createNotification,
	deleteNotifications,
	getNotification,
	type ApiNotification,
} from "./helpers/notifications.ts";
import {
	clearRequests,
	hookUrl,
	receivedRequests,
	setStatus,
	waitForMessages,
} from "./helpers/receiver-mock.ts";
import {
	applicationEvents,
	createOnlineAgent,
	getApplication,
	listApplications,
	newAuthenticatedContext,
	waitForApplication,
	type ApiAgent,
} from "./helpers/setup.ts";

const IMAGE = BUSYBOX_IMAGE;
// Refused immediately by the daemon, so the failing deployment doesn't depend on the network
const UNPULLABLE_IMAGE = "127.0.0.1:1/e2e/missing:1";
// The healthcheck passes while this file exists, so tests can fail it with docker exec
const HEALTHY_FILE = "/tmp/healthy";
// The agent redacts the value of credential labels like this one in the inspect output
const CREDENTIAL_LABEL = "traefik.http.middlewares.e2e-auth.basicauth.users";
const CREDENTIAL_LABEL_VALUE = "e2e:credential-hash-value";

const AGENT_NAME = "E2E Deploy Agent";
const REPO = "e2e/deploy-main";
const CASCADE_REPO = "e2e/deploy-cascade";
const OFFLINE_REPO = "e2e/deploy-offline";
const MOVE_REPO = "e2e/deploy-move";
const APP_NAME = "E2E Deploy App";
const CASCADE_APP_NAME = "E2E Cascade App";
const OFFLINE_APP_NAME = "E2E Offline App";
const MOVE_APP_NAME = "E2E Move App";
const RENAMED_APP_NAME = "E2E Moved App";
const MOVE_TARGET_AGENT_NAME = "E2E Move Target Agent";
const API_TOKEN_NAME = "E2E Deploy Token";
const DEPLOY_PROMPT = "These changes affect the deployment. Deploy now to apply them.";
const COMPOSE_PATH = "apps/demo/compose.yaml";

const NOTIFY_REPO = "e2e/deploy-notify";
const NOTIFY_APP_NAME = "E2E Notify Failing App";
const SUCCESS_HOOK = "deploy-success";
const FAILURE_HOOK = "deploy-failure";
const SCOPED_HOOK = "deploy-scoped";
const DISABLED_HOOK = "deploy-disabled";
const NOTIFY_HOOKS = [SUCCESS_HOOK, FAILURE_HOOK, SCOPED_HOOK, DISABLED_HOOK];
const DEPLOYMENT_EVENTS = ["application.deployment.succeeded", "application.deployment.failed"];

const POLICY_REPO = "e2e/deploy-policy";
const POLICY_ERROR = "deployment rejected by security policy";
const IDLE = "while true; do sleep 1; done";

function policyComposeFile(serviceConfig: string, extra = "", script = IDLE) {
	return `services:
  app:
    image: ${IMAGE}
    pull_policy: if_not_present
    command: ["sh", "-c", "${script}"]
    stop_grace_period: 1s
${serviceConfig}${extra}`;
}

const rejectedCases = [
	{
		title: "privileged mode",
		name: "E2E Policy Privileged",
		project: "e2e-policy-privileged",
		compose: policyComposeFile("    privileged: true\n"),
		violation: 'service "app": privileged mode is not allowed',
	},
	{
		title: "a dangerous capability",
		name: "E2E Policy Capability",
		project: "e2e-policy-capability",
		compose: policyComposeFile("    cap_add:\n      - SYS_ADMIN\n"),
		violation: 'service "app": cap_add "SYS_ADMIN" is not allowed',
	},
	{
		title: "a Docker socket bind mount",
		name: "E2E Policy Socket",
		project: "e2e-policy-socket",
		compose: policyComposeFile("    volumes:\n      - /var/run/docker.sock:/var/run/docker.sock\n"),
		violation: 'bind mount source "/var/run/docker.sock"',
	},
	{
		title: "a sensitive host path bind mount",
		name: "E2E Policy Host Path",
		project: "e2e-policy-host-path",
		compose: policyComposeFile("    volumes:\n      - /etc:/host-etc:ro\n"),
		violation: 'bind mount source "/etc" is under sensitive host path "/etc"',
	},
	{
		title: "a disallowed security option",
		name: "E2E Policy Security Opt",
		project: "e2e-policy-security-opt",
		compose: policyComposeFile("    security_opt:\n      - seccomp=unconfined\n"),
		violation: 'service "app": security_opt "seccomp=unconfined" is not allowed',
	},
];

const SAFE_NAME = "E2E Policy Safe";
const SAFE_PROJECT = "e2e-policy-safe";
const SAFE_VOLUME = `${SAFE_PROJECT}_data`;
const safeCompose = policyComposeFile(
	`    volumes:
      - data:/named
      - ./bound/data:/bound
`,
	`volumes:
  data:
`,
	`echo named > /named/file; echo bind > /bound/file; ${IDLE}`,
);

const policyPath = (name: string) => `${name.toLowerCase().replaceAll(" ", "-")}/compose.yaml`;

/** Starts without the healthy file, so its healthcheck fails right away. */
function unhealthyComposeFile(version: number) {
	return composeFile(version).replace(`touch ${HEALTHY_FILE}; `, "");
}

function composeFile(version: number, image = IMAGE) {
	return `services:
  app:
    image: ${image}
    pull_policy: if_not_present
    command: ["sh", "-c", "touch ${HEALTHY_FILE}; while true; do sleep 1; done"]
    # PID 1 ignores SIGTERM, which would make every stop wait for the default 10 seconds
    stop_grace_period: 1s
    environment:
      APP_VERSION: "${version}"
    labels:
      ${CREDENTIAL_LABEL}: "${CREDENTIAL_LABEL_VALUE}"
    healthcheck:
      test: ["CMD", "test", "-f", "${HEALTHY_FILE}"]
      interval: 2s
      retries: 1
`;
}

test.describe.configure({ mode: "serial", timeout: 120_000 });

let agent: ApiAgent;
let repo: ApiRepository;
let appId = "";
let cascadeAppId = "";
let offlineAppId = "";
let moveAppId = "";
let moveTargetAgent: ApiAgent | undefined;
let policyRepo: ApiRepository | undefined;
const policyAppIds = new Map<string, string>();
// The compose project the agent derived from the application name, read from its containers
let project = "";
let containerId = "";
let initialCommit: { sha: string; message: string };

test.beforeAll(async ({ browser }) => {
	// Pulling here keeps the registry out of the deploy assertions
	pullImage(IMAGE);

	const context = await newAuthenticatedContext(browser);
	try {
		const page = await context.newPage();
		repo = await seedRepository(
			page,
			REPO,
			{},
			{
				branches: {
					main: { files: { "README.md": "# Deploy\n" } },
					dev: { files: { "README.md": "# Deploy\n" } },
				},
			},
		);
		initialCommit = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(1) },
			message: "Add demo app",
		});
		agent = await createOnlineAgent(page, AGENT_NAME);
	} finally {
		await context.close();
	}
});

test.afterAll(async ({ browser }) => {
	const context = await newAuthenticatedContext(browser);
	try {
		const page = await context.newPage();
		// Never connected, so it can't undeploy, deleting it removes its applications
		if (moveTargetAgent) {
			await api(page, "DELETE", `/agents/${moveTargetAgent.id}`);
		}
		// Deleting through the hub lets the agent clean up, the rest is the fallback
		for (const application of await listApplications(page)) {
			await api(page, "DELETE", `/applications/${application.id}`);
		}
		for (const { id, name } of await listRepositories(page)) {
			if ([REPO, CASCADE_REPO, OFFLINE_REPO, MOVE_REPO, POLICY_REPO, NOTIFY_REPO].includes(name)) {
				await api(page, "DELETE", `/repositories/${id}`);
			}
		}
		await api(page, "DELETE", `/agents/${agent.id}`);
	} catch {
		// The containers are removed below either way
	} finally {
		await context.close();
		stopAgent();
		removeApplicationContainers(appId);
		removeApplicationContainers(cascadeAppId);
		removeApplicationContainers(offlineAppId);
		removeApplicationContainers(moveAppId);
		policyAppIds.forEach(removeApplicationContainers);
		removeVolumes(SAFE_VOLUME);
	}
});

async function selectOption(page: Page, trigger: Locator, label: string) {
	await trigger.click();
	await page.getByRole("option", { name: label, exact: true }).click();
}

async function fillApplicationWizard(
	page: Page,
	name: string,
	{
		repositoryName = REPO,
		selectFiles,
	}: {
		repositoryName?: string;
		selectFiles?: (dialog: Locator) => Promise<void>;
	} = {},
) {
	await gotoApp(page, "/applications");
	await page.getByRole("button", { name: "New Application" }).first().click();
	const dialog = page.getByRole("dialog");

	await dialog.locator("#name").fill(name);
	await selectOption(page, dialog.locator("#agent-select"), AGENT_NAME);
	await dialog.getByRole("button", { name: "Next" }).click();

	await selectOption(page, dialog.locator("#repository-select"), repositoryName);
	await selectOption(page, dialog.locator("#branch-select"), "main");
	const composeField = dialog.getByRole("group", { name: "Compose File", exact: true });
	for (const segment of COMPOSE_PATH.split("/")) {
		await composeField.getByRole("button", { name: segment, exact: true }).click();
	}
	await expect(composeField.getByText(COMPOSE_PATH, { exact: true })).toBeVisible();
	await expect(
		composeField.getByRole("button", { name: "Browse files for Compose" }),
	).toHaveAttribute("aria-expanded", "false");
	await selectFiles?.(dialog);
	await dialog.getByRole("button", { name: "Next" }).click();
	return dialog;
}

/** The application's card in the list, not the overview's last deployment link. */
function applicationListEntry(page: Page, name: string) {
	return page
		.locator("[data-slot='card']")
		.filter({ has: page.getByRole("heading", { name, exact: true }) });
}

function repositoryCard(page: Page) {
	return page.locator("[data-slot='card']", { hasText: REPO });
}

async function syncRepositoryInUi(page: Page) {
	await gotoApp(page, "/repositories");
	await repositoryCard(page)
		.getByRole("button", { name: `Actions for ${REPO}` })
		.click();
	await page.getByRole("menuitem", { name: "Sync" }).click();
	await expect(page.getByText("Sync triggered")).toBeVisible();
}

function runningVersion() {
	const containers = appContainers(appId);
	if (containers.length !== 1) {
		return undefined;
	}
	return inspectContainer(containers[0].id).env.APP_VERSION;
}

async function expectRedeployed(page: Page, version: number, sha: string) {
	await expect.poll(runningVersion, { timeout: 60_000 }).toBe(String(version));
	await waitForApplication(
		page,
		appId,
		(app) => app.commit === sha && app.syncStatus === "synced" && app.healthStatus === "healthy",
	);
}

function eventFor(
	events: Awaited<ReturnType<typeof applicationEvents>>,
	source: string,
	sha: string,
) {
	return events.find((event) => event.source === source && event.commitHash === sha);
}

async function expectEvent(page: Page, source: string, sha: string, status: string) {
	await expect
		.poll(async () => eventFor(await applicationEvents(page, appId), source, sha)?.status, {
			timeout: 30_000,
		})
		.toBe(status);
}

async function getAgent(page: Page) {
	const { body } = await api(page, "GET", `/agents/${agent.id}`);
	return body as ApiAgent;
}

/** Creates a repository with its own application and waits until it runs healthy. */
async function deployInSeparateRepository(page: Page, repoName: string, name: string) {
	const separateRepo = await seedRepository(
		page,
		repoName,
		{},
		{ branches: { main: { files: { "compose.yaml": composeFile(1) } } } },
	);
	const created = await api(page, "POST", "/applications", {
		name,
		repositoryId: separateRepo.id,
		agentId: agent.id,
		branch: "main",
		path: "compose.yaml",
	});
	expect(created.status).toBe(201);
	const id = created.body.id as string;
	await waitForApplication(
		page,
		id,
		(app) => app.syncStatus === "synced" && app.healthStatus === "healthy",
	);
	expect(appContainers(id)).toHaveLength(1);
	return { repo: separateRepo, appId: id };
}

async function deleteRepositoryInUi(page: Page, repoName: string) {
	await gotoApp(page, "/repositories");
	await page
		.locator("[data-slot='card']", { hasText: repoName })
		.getByRole("button", { name: `Actions for ${repoName}` })
		.click();
	await page.getByRole("menu").getByRole("button", { name: "Delete" }).click();
	await page.getByRole("dialog").getByRole("button", { name: "Proceed" }).click();
}

async function updateRepository(page: Page, body: Record<string, unknown>) {
	const response = await api(page, "PUT", `/repositories/${repo.id}`, body);
	expect(response.status).toBe(200);
	return response.body as ApiRepository;
}

test("syncs selected additional files and restores them on rollback", async ({ page }) => {
	test.setTimeout(120_000);
	const repoName = "e2e/deploy-extra-files";
	const name = "E2E Extra Files";
	const project = "e2e-extra-files";
	const selectedPath = "apps/demo/config/site.txt";
	const compose = policyComposeFile(
		`    user: "65534:65534"
    volumes:
      - ./config/site.txt:/site.txt:ro
`,
	);
	const repo = await seedRepository(
		page,
		repoName,
		{},
		{ branches: { main: { files: { [COMPOSE_PATH]: compose, [selectedPath]: "first" } } } },
	);
	let id: string | undefined;
	try {
		const dialog = await fillApplicationWizard(page, name, {
			repositoryName: repoName,
			selectFiles: async (dialog) => {
				const composeField = dialog.getByRole("group", { name: "Compose File", exact: true });
				const additionalFiles = dialog.getByRole("group", {
					name: "Additional files",
					exact: true,
				});
				await composeField.getByRole("button", { name: "Browse files for Compose" }).click();
				await additionalFiles.getByRole("button", { name: "Browse files to add" }).click();
				const composeSearch = composeField.getByRole("searchbox", {
					name: "Search files for Compose",
				});
				await composeSearch.fill("CONFIG/SITE");
				await expect(composeField.getByText("No results.")).toBeVisible();
				await composeSearch.fill(COMPOSE_PATH.toUpperCase());
				await composeField.getByRole("button", { name: COMPOSE_PATH, exact: true }).click();

				const search = additionalFiles.getByRole("searchbox", { name: "Search files to add" });
				await search.fill("CONFIG/SITE");
				await expect(
					additionalFiles.getByRole("button", { name: "config/site.txt", exact: true }),
				).toBeVisible();
				await search.clear();
				await additionalFiles.getByRole("button", { name: "config", exact: true }).click();
				await additionalFiles.getByRole("button", { name: "site.txt", exact: true }).click();
				await expect(additionalFiles.getByText("./config/site.txt", { exact: true })).toBeVisible();
			},
		});
		await dialog.getByRole("button", { name: "Add Application" }).click();
		await expect(page.getByText("Application created")).toBeVisible();
		const application = (await listApplications(page)).find((app) => app.name === name);
		expect(application).toBeDefined();
		const applicationId = application!.id;
		id = applicationId;
		const readConfig = () =>
			execInContainer(appContainers(applicationId)[0].id, ["cat", "/site.txt"]);
		const sync = async () => {
			expect((await api(page, "POST", `/repositories/${repo.id}/sync`)).status).toBe(202);
		};
		const initial = await waitForApplication(
			page,
			applicationId,
			(app) => app.syncStatus === "synced",
		);
		expect(initial.additionalFilePaths).toEqual([selectedPath]);
		expect(readConfig()).toBe("first");

		const updated = await commit(repoName, { files: { [selectedPath]: "second" } });
		await sync();
		const second = await waitForApplication(
			page,
			applicationId,
			(app) => app.commit === updated.sha && app.syncStatus === "synced",
		);
		expect(second.composeFile).toBe(compose);
		expect(second.currentDeploymentId).toBeTruthy();
		expect(readConfig()).toBe("second");

		await commit(repoName, { files: { [selectedPath]: null } });
		const [running] = appContainers(applicationId);
		await sync();
		await waitForApplication(
			page,
			applicationId,
			(app) => app.syncStatus === "out_of_sync" && !!app.lastSyncError?.includes(selectedPath),
		);
		expect(appContainers(applicationId)[0].id).toBe(running.id);
		expect(readConfig()).toBe("second");

		await commit(repoName, { files: { [COMPOSE_PATH]: policyComposeFile("") } });
		await gotoApp(page, `/applications/${applicationId}/settings/general`);
		const composeField = page.getByRole("group", { name: "Compose File", exact: true });
		const browseCompose = composeField.getByRole("button", { name: "Browse files for Compose" });
		await browseCompose.click();
		await expect(
			composeField.getByRole("button", { name: "compose.yaml", exact: true }),
		).toHaveAttribute("aria-pressed", "true");
		await browseCompose.click();
		await page.getByRole("button", { name: `Remove ${selectedPath}` }).click();
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expect(page.getByText(DEPLOY_PROMPT)).toBeVisible();
		expect((await getApplication(page, applicationId)).additionalFilePaths).toEqual([]);
		await sync();
		await waitForApplication(page, applicationId, (app) => app.syncStatus === "synced");
		expect(
			runWithAgentVolumes(["test", "!", "-e", `/deployments/${project}/config/site.txt`]).status,
		).toBe(0);

		const rollback = await api(
			page,
			"POST",
			`/applications/${applicationId}/deployments/${second.currentDeploymentId!}/rollback`,
		);
		expect(rollback.status).toBe(202);
		await waitForApplication(page, applicationId, (app) => app.rolledBackCommit === updated.sha);
		expect(readConfig()).toBe("second");
	} finally {
		if (id) {
			await api(page, "DELETE", `/applications/${id}`);
			removeApplicationContainers(id);
		}
		await api(page, "DELETE", `/repositories/${repo.id}`);
	}
});

test.describe("Deploy an application", () => {
	test("create it in the UI", async ({ page }) => {
		const dialog = await fillApplicationWizard(page, APP_NAME);
		await dialog.getByRole("button", { name: "Add Application" }).click();

		await expect(page.getByText("Application created")).toBeVisible();
		const application = (await listApplications(page)).find((item) => item.name === APP_NAME);
		expect(application).toBeDefined();
		appId = application!.id;
		expect(await getApplication(page, appId)).toMatchObject({
			agentId: agent.id,
			repositoryId: repo.id,
			branch: "main",
			path: COMPOSE_PATH,
			commit: initialCommit.sha,
		});
		await expect(applicationListEntry(page, APP_NAME)).toBeVisible();
	});

	test("the agent deploys it to Docker", async ({ page }) => {
		const application = await waitForApplication(
			page,
			appId,
			(app) => app.syncStatus === "synced" && app.healthStatus === "healthy",
		);
		expect(application.commit).toBe(initialCommit.sha);
		expect(application.commitMessage).toBe(initialCommit.message);
		expect(application.lastSyncError).toBeUndefined();
		expect(application.composeFile).toBe(composeFile(1));

		const containers = appContainers(appId);
		expect(containers).toHaveLength(1);
		expect(containers[0].state).toBe("running");
		containerId = containers[0].id;
		const container = inspectContainer(containerId);
		expect(container.image).toBe(IMAGE);
		// The hub can report healthy before Docker finished the first healthcheck
		await expect
			.poll(() => inspectContainer(containerId).health, { timeout: 30_000 })
			.toBe("healthy");
		expect(container.env.APP_VERSION).toBe("1");
		expect(container.labels["orca-cd.application-id"]).toBe(appId);
		expect(container.labels["managed_by"]).toBe("orca-cd");

		project = composeProject(appId)!;
		expect(project).toBe("e2e-deploy-app");
		expect(deployedComposeFile(project)).toBe(composeFile(1));

		await gotoApp(page, `/applications/${appId}/details`);
		await expect(page.getByText("Synced", { exact: true })).toBeVisible();
		await expect(page.getByText("Healthy", { exact: true })).toBeVisible();
		await expect(page.getByText(initialCommit.sha.slice(0, 7))).toBeVisible();
		await expect(page.getByText(initialCommit.message)).toBeVisible();

		const events = await applicationEvents(page, appId);
		expect(events).toHaveLength(1);
		expect(events[0]).toMatchObject({
			type: "deployment",
			source: "application_created",
			status: "succeeded",
		});
		await gotoApp(page, `/applications/${appId}/history`);
		const item = page.getByRole("listitem").filter({ hasText: "Application created" });
		await expect(item).toHaveCount(1);
		await expect(item).toContainText("Deployment");
		await expect(item).toContainText("Succeeded");

		await page.getByRole("button", { name: "Table view" }).click();
		const row = page.getByRole("row").filter({ hasText: "Application created" });
		await expect(row).toHaveCount(1);
		await expect(row).toContainText("Deployment");
		await expect(row).toContainText("Succeeded");
	});

	test("the history follows a deployment without a reload", async ({ page }) => {
		await gotoApp(page, `/applications/${appId}/history`);
		const deployments = page.getByRole("listitem").filter({ hasText: "Succeeded" });
		await expect(deployments).toHaveCount(1);

		expect((await api(page, "POST", `/applications/${appId}/deploy`)).status).toBe(202);

		await expect(deployments).toHaveCount(2, { timeout: 60_000 });
		await waitForApplication(
			page,
			appId,
			(app) => app.syncStatus === "synced" && app.healthStatus === "healthy",
		);
	});

	test("deploy it again manually", async ({ page }) => {
		const manualDeployments = async () =>
			(await applicationEvents(page, appId)).filter(
				(event) => event.source === "manual" && event.status === "succeeded",
			).length;
		const before = await manualDeployments();
		await gotoApp(page, `/applications/${appId}/details`);
		await page.getByRole("button", { name: "Deploy", exact: true }).click();
		await expect(page.getByText("Deployment started")).toBeVisible();

		await expect.poll(manualDeployments, { timeout: 60_000 }).toBe(before + 1);
		await waitForApplication(
			page,
			appId,
			(app) => app.syncStatus === "synced" && app.healthStatus === "healthy",
		);
		expect(appContainers(appId)).toHaveLength(1);
		expect(runningVersion()).toBe("1");
	});

	test("deploy it with an API token", async ({ page }) => {
		const manualDeployments = async () =>
			(await applicationEvents(page, appId)).filter(
				(event) => event.source === "manual" && event.status === "succeeded",
			).length;
		const before = await manualDeployments();
		const token = await createApiTokenInUi(page, API_TOKEN_NAME, ["application:deploy"]);
		const client = await tokenClient(token);
		try {
			const response = await client.post(`/api/v1/applications/${appId}/deploy`);
			expect(response.status()).toBe(202);
			await expect.poll(manualDeployments, { timeout: 60_000 }).toBe(before + 1);
		} finally {
			await client.dispose();
			await deleteApiTokens(page, [API_TOKEN_NAME]);
		}
		await waitForApplication(
			page,
			appId,
			(app) => app.syncStatus === "synced" && app.healthStatus === "healthy",
		);
	});

	test("pull images from the application details", async ({ page }) => {
		await page.goto(`/applications/${appId}/details`);
		await page.getByRole("button", { name: "More deploy options" }).click();
		await page.getByRole("menuitem", { name: /Pull images/ }).click();
		await expect(page.getByText("Image pull started")).toBeVisible();

		// The image is already up to date, so the pull finishes without a redeploy.
		await expect
			.poll(
				async () =>
					(await applicationEvents(page, appId)).find(
						(event) => event.type === "image_update" && event.source === "manual",
					)?.status,
				{ timeout: 30_000 },
			)
			.toBe("no_change");
		await waitForApplication(
			page,
			appId,
			(app) => app.syncStatus === "synced" && app.healthStatus === "healthy",
		);
	});

	test("rejects a duplicate name", async ({ page }) => {
		// Names are compared case-insensitively
		const dialog = await fillApplicationWizard(page, APP_NAME.toLowerCase());
		await dialog.getByRole("button", { name: "Add Application" }).click();

		await expect(page.getByText("an application with this name already exists")).toBeVisible();
		await dialog.getByRole("button", { name: "Cancel" }).click();
		expect(await listApplications(page)).toHaveLength(1);
		expect(appContainers(appId)).toHaveLength(1);
	});
});

test.describe("Redeploy on change", () => {
	test("manual repository sync", async ({ page }) => {
		const { sha, message } = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(2) },
			message: "Bump to v2",
		});

		await syncRepositoryInUi(page);

		await expectRedeployed(page, 2, sha);
		const [container] = appContainers(appId);
		expect(container.id).not.toBe(containerId);
		containerId = container.id;
		expect(deployedComposeFile(project)).toBe(composeFile(2));
		await expectEvent(page, "manual", sha, "succeeded");

		await gotoApp(page, `/applications/${appId}/details`);
		await expect(page.getByText(sha.slice(0, 7))).toBeVisible();
		await expect(page.getByText(message)).toBeVisible();
		await gotoApp(page, "/repositories");
		await expect(repositoryCard(page).getByText("Success", { exact: true })).toBeVisible();
	});

	test("repository sync from the application details", async ({ page }) => {
		const { sha, message } = await commit(REPO, {
			files: { "README.md": "# Demo\n" },
			message: "Add readme",
		});

		await gotoApp(page, `/applications/${appId}/details`);
		await page.getByRole("button", { name: "More deploy options" }).click();
		await page.getByRole("menuitem", { name: /Sync repository/ }).click();
		await expect(page.getByText("Sync triggered")).toBeVisible();

		await expectEvent(page, "manual", sha, "no_change");
		await waitForApplication(page, appId, (app) => app.commit === sha);
		await expect(page.getByText(sha.slice(0, 7))).toBeVisible();
		await expect(page.getByText(message)).toBeVisible();
		expect(appContainers(appId).map((container) => container.id)).toEqual([containerId]);
	});

	test("repository webhook", async ({ page }) => {
		const { webhookSecret } = await updateRepository(page, { syncType: "webhook" });
		expect(webhookSecret).toBeTruthy();
		const before = await applicationEvents(page, appId);
		const { sha } = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(3) },
			message: "Bump to v3",
		});

		const webhook = await pwRequest.newContext({ baseURL: APP_URL });
		const post = (secret: string, data: object) =>
			webhook.post(`/api/v1/webhooks/repositories/${repo.id}`, {
				headers: { Origin: APP_URL, Authorization: `Bearer ${secret}` },
				data,
			});
		try {
			expect((await post("wrong-secret", { branch: "main" })).status()).toBe(401);
			expect((await post(webhookSecret!, { branch: "dev" })).status()).toBe(204);
			expect(runningVersion()).toBe("2");
			expect(await applicationEvents(page, appId)).toHaveLength(before.length);

			expect((await post(webhookSecret!, { branch: "main" })).status()).toBe(204);
		} finally {
			await webhook.dispose();
		}

		await expectRedeployed(page, 3, sha);
		await expectEvent(page, "repository_webhook", sha, "succeeded");
		await updateRepository(page, { syncType: "manual" });
	});

	test("repository polling", async ({ page }) => {
		test.slow();
		await updateRepository(page, { syncType: "polling", pollingIntervalSeconds: 30 });
		try {
			const { sha } = await commit(REPO, {
				files: { [COMPOSE_PATH]: composeFile(4) },
				message: "Bump to v4",
			});

			await expect.poll(runningVersion, { timeout: 120_000 }).toBe("4");
			await expectRedeployed(page, 4, sha);
			await expectEvent(page, "repository_polling", sha, "succeeded");
		} finally {
			await updateRepository(page, { syncType: "manual" });
		}
	});

	test("a failing deployment is reported and a fix recovers", async ({ page }) => {
		const versionBefore = runningVersion();
		const idsBefore = appContainers(appId).map((container) => container.id);
		const broken = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(5, UNPULLABLE_IMAGE) },
			message: "Break the image",
		});

		await syncRepositoryInUi(page);

		const failed = await waitForApplication(
			page,
			appId,
			(app) => app.commit === broken.sha && app.syncStatus === "out_of_sync" && !!app.lastSyncError,
		);
		expect(failed.syncStatus).toBe("out_of_sync");
		// Health follows the containers, and the previous version keeps running
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
		await expectEvent(page, "manual", broken.sha, "failed");
		const event = eventFor(await applicationEvents(page, appId), "manual", broken.sha);
		expect(event?.errorMessage).toBeTruthy();

		expect(appContainers(appId).map((container) => container.id)).toEqual(idsBefore);
		expect(runningVersion()).toBe(versionBefore);

		await gotoApp(page, `/applications/${appId}/details`);
		await expect(page.getByText("Sync failed")).toBeVisible();
		await expect(page.getByText("Out of Sync", { exact: true })).toBeVisible();
		await expect(page.getByText(broken.sha.slice(0, 7))).toBeVisible();
		await gotoApp(page, `/applications/${appId}/history`);
		const item = page.getByRole("listitem").filter({ hasText: broken.sha.slice(0, 7) });
		await expect(item).toContainText("Failed");

		const fixed = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(6) },
			message: "Fix the image",
		});
		await syncRepositoryInUi(page);

		await expectRedeployed(page, 6, fixed.sha);
		expect((await getApplication(page, appId)).lastSyncError).toBeUndefined();
		await expectEvent(page, "manual", fixed.sha, "succeeded");
		await gotoApp(page, `/applications/${appId}/details`);
		await expect(page.getByText("Sync failed")).toHaveCount(0);
		await expect(page.getByText("Synced", { exact: true })).toBeVisible();
		await expect(page.getByText("Healthy", { exact: true })).toBeVisible();
		containerId = appContainers(appId)[0].id;
	});

	test("a repository sync failure is shown on the repository", async ({ page }) => {
		const before = await applicationEvents(page, appId);
		await requireToken(REPO, "secret-token");
		try {
			await syncRepositoryInUi(page);

			await expect(repositoryCard(page).getByText("Failed", { exact: true })).toBeVisible();
			const failed = (await api(page, "GET", `/repositories/${repo.id}`)).body as ApiRepository;
			expect(failed.syncStatus).toBe("failed");
			expect(failed.lastSyncError).toMatch(/authentication failed or access denied/i);

			await expect
				.poll(async () => (await applicationEvents(page, appId)).length, { timeout: 30_000 })
				.toBe(before.length + 1);
			const [event] = await applicationEvents(page, appId);
			expect(event).toMatchObject({ type: "commit_sync", source: "manual", status: "failed" });
			expect(event.errorMessage).toMatch(/authentication failed or access denied/i);
		} finally {
			await requireToken(REPO, null);
		}

		await syncRepositoryInUi(page);
		await expect(repositoryCard(page).getByText("Success", { exact: true })).toBeVisible();
		const recovered = (await api(page, "GET", `/repositories/${repo.id}`)).body as ApiRepository;
		expect(recovered.lastSyncError).toBeNull();
	});

	test("an unchanged commit does not recreate the container", async ({ page }) => {
		const idsBefore = appContainers(appId).map((container) => container.id);
		expect(idsBefore).toHaveLength(1);
		const countNoChange = async () =>
			(await applicationEvents(page, appId)).filter((event) => event.status === "no_change").length;
		const before = await countNoChange();

		await syncRepositoryInUi(page);

		await expect.poll(countNoChange, { timeout: 30_000 }).toBe(before + 1);
		expect(appContainers(appId).map((container) => container.id)).toEqual(idsBefore);
		expect(runningVersion()).toBe("6");
	});
});

test.describe("Runtime health", () => {
	const healthBadge = (page: Page, label: string) => page.getByText(label, { exact: true });

	test("a failing healthcheck marks the application unhealthy", async ({ page }) => {
		const [container] = appContainers(appId);
		expect(container.state).toBe("running");
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");

		// The page stays open, so the status change has to arrive through live updates
		await gotoApp(page, `/applications/${appId}/details`);
		await expect(healthBadge(page, "Healthy")).toBeVisible();

		execInContainer(container.id, ["rm", HEALTHY_FILE]);
		try {
			await expect
				.poll(() => inspectContainer(container.id).health, { timeout: 30_000 })
				.toBe("unhealthy");

			await expect(healthBadge(page, "Unhealthy")).toBeVisible({ timeout: 30_000 });
			await expect(healthBadge(page, "Healthy")).toHaveCount(0);
			const unhealthy = await getApplication(page, appId);
			expect(unhealthy.healthStatus).toBe("unhealthy");
			// A runtime health change must not touch the sync state
			expect(unhealthy.syncStatus).toBe("synced");
			expect(unhealthy.lastSyncError).toBeUndefined();

			await gotoApp(page, "/applications");
			await expect(
				applicationListEntry(page, APP_NAME).getByText("Unhealthy", { exact: true }),
			).toBeVisible();
		} finally {
			execInContainer(container.id, ["touch", HEALTHY_FILE]);
		}
	});

	test("the application recovers once the healthcheck passes again", async ({ page }) => {
		const [container] = appContainers(appId);
		await gotoApp(page, `/applications/${appId}/details`);
		// The previous test restored the file, but the hub may not have processed it yet
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
		await expect(healthBadge(page, "Healthy")).toBeVisible();

		execInContainer(container.id, ["rm", HEALTHY_FILE]);
		try {
			await expect(healthBadge(page, "Unhealthy")).toBeVisible({ timeout: 30_000 });
		} finally {
			execInContainer(container.id, ["touch", HEALTHY_FILE]);
		}

		await expect(healthBadge(page, "Healthy")).toBeVisible({ timeout: 30_000 });
		await expect(healthBadge(page, "Unhealthy")).toHaveCount(0);
		const recovered = await waitForApplication(
			page,
			appId,
			(app) => app.healthStatus === "healthy",
		);
		expect(recovered.syncStatus).toBe("synced");
		expect(appContainers(appId).map((item) => item.id)).toEqual([container.id]);
	});

	test("a stopped container marks the application stopped", async ({ page }) => {
		const [container] = appContainers(appId);
		await page.goto(`/applications/${appId}/details`);
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
		await expect(healthBadge(page, "Healthy")).toBeVisible();

		stopContainer(container.id);
		try {
			await expect(healthBadge(page, "Stopped")).toBeVisible({ timeout: 30_000 });
			await expect(healthBadge(page, "Healthy")).toHaveCount(0);
			const stopped = await getApplication(page, appId);
			expect(stopped.healthStatus).toBe("stopped");
			expect(stopped.syncStatus).toBe("synced");
		} finally {
			startContainer(container.id);
		}

		await expect(healthBadge(page, "Healthy")).toBeVisible({ timeout: 30_000 });
		await expect(healthBadge(page, "Stopped")).toHaveCount(0);
	});

	test("the health page shows the availability and the runtime incidents", async ({ page }) => {
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");

		// The previous tests made the application unhealthy and stopped it
		const { status, body } = await api(page, "GET", `/applications/${appId}/health?range=24h`);
		expect(status).toBe(200);
		const stats = body as { availability: number | null; incidentCount: number };
		expect(stats.incidentCount).toBeGreaterThanOrEqual(3);
		expect(stats.availability).not.toBeNull();
		expect(stats.availability).toBeLessThan(100);

		await gotoApp(page, `/applications/${appId}/health?range=24h`);
		await expect(page.getByRole("heading", { name: "Health" })).toBeVisible();
		// The availability legend also contains "Healthy", so match the status badge only
		await expect(
			page.locator("[data-slot='badge']").filter({ hasText: /^Healthy$/ }),
		).toBeVisible();
		await expect(page.getByText(/^\d{1,3}\.\d{2}%$/)).toBeVisible();
		await expect(page.getByRole("row").filter({ hasText: "Unhealthy" }).first()).toBeVisible();
		await expect(
			page.getByRole("row").filter({ hasText: "All containers are stopped" }),
		).toBeVisible();
	});
});

test.describe("Container monitoring API", () => {
	const TOKEN_NAME = "E2E Inspect Token";

	test("lists the containers of the application", async ({ page }) => {
		const [container] = appContainers(appId);
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");

		const { status, body } = await api(page, "GET", `/applications/${appId}/containers`);
		expect(status, JSON.stringify(body)).toBe(200);
		expect(body.containers).toHaveLength(1);
		const [listed] = body.containers;
		expect(listed.id.startsWith(container.id)).toBe(true);
		expect(listed).toMatchObject({ service: "app", state: "running", health: "healthy" });
		expect(listed.image).toBe(IMAGE);
		expect(Date.parse(listed.startedAt)).not.toBeNaN();
	});

	test("inspect never returns environment variables or credential labels", async ({ page }) => {
		const [container] = appContainers(appId);

		const { status, body } = await api(
			page,
			"GET",
			`/applications/${appId}/containers/${container.id}/inspect`,
		);
		expect(status, JSON.stringify(body)).toBe(200);

		const inspectJson: string = body.inspectJson;
		expect(inspectJson).not.toContain("APP_VERSION");
		expect(inspectJson).not.toContain(CREDENTIAL_LABEL_VALUE);

		const inspected = JSON.parse(inspectJson);
		expect(inspected.Config.Env).toBeUndefined();
		expect(inspected.Config.Labels[CREDENTIAL_LABEL]).toBe("[redacted]");
		expect(inspected.Config.Image).toBe(IMAGE);
	});

	test("rejects containers that don't belong to the application", async ({ page }) => {
		const inspect = (id: string) =>
			api(page, "GET", `/applications/${appId}/containers/${id}/inspect`);

		// A well-formed ID of a container the application doesn't have
		const unknown = await inspect("0123456789abcdef0123456789abcdef");
		expect(unknown.status).toBe(404);
		expect(unknown.body.error).toBe("container not found");

		expect((await inspect("not-a-container")).status).toBe(400);
	});

	test("inspecting needs its own permission, listing only view access", async ({ page }) => {
		const [container] = appContainers(appId);
		const token = await createApiTokenInUi(page, TOKEN_NAME, ["application:read"]);
		const client = await tokenClient(token);
		try {
			const list = await client.get(`/api/v1/applications/${appId}/containers`);
			expect(list.status()).toBe(200);
			const inspect = await client.get(
				`/api/v1/applications/${appId}/containers/${container.id}/inspect`,
			);
			expect(inspect.status()).toBe(403);
			expect(await inspect.text()).not.toContain("Config");
		} finally {
			await client.dispose();
			await deleteApiTokens(page, [TOKEN_NAME]);
		}

		const inspectToken = await createApiTokenInUi(page, TOKEN_NAME, ["application:inspect"]);
		const inspectClient = await tokenClient(inspectToken);
		try {
			const inspect = await inspectClient.get(
				`/api/v1/applications/${appId}/containers/${container.id}/inspect`,
			);
			expect(inspect.status()).toBe(200);
		} finally {
			await inspectClient.dispose();
			await deleteApiTokens(page, [TOKEN_NAME]);
		}
	});

	test.describe("streams", () => {
		const containerPath = (id: string) => `/applications/${appId}/containers/${id}`;
		const texts = async (stream: EventStreamHandle) =>
			(await loggedLines(stream)).map((line) => line.text);
		const uniqueMarker = (name: string) => `e2e-${name}-${Date.now()}`;

		test("the logs are followed live and tell stdout from stderr", async ({ page }) => {
			const [container] = appContainers(appId);
			const marker = uniqueMarker("logs");
			logFromContainer(container.id, `${marker}-out`);
			logFromContainer(container.id, `${marker}-err`, "stderr");

			const stream = await openEventStream(
				page,
				`${containerPath(container.id)}/logs/stream?tail=50`,
			);
			try {
				await expect
					.poll(() => texts(stream), { timeout: 20_000 })
					.toEqual(expect.arrayContaining([`${marker}-out`, `${marker}-err`]));

				const lines = await loggedLines(stream);
				const out = lines.find((line) => line.text === `${marker}-out`);
				const err = lines.find((line) => line.text === `${marker}-err`);
				expect(out?.stream).toBe("stdout");
				expect(err?.stream).toBe("stderr");
				expect(out?.timestamp).toMatch(/^\d{4}-\d{2}-\d{2}T[\d:.]+Z$/);

				logFromContainer(container.id, `${marker}-live`);
				await expect.poll(() => texts(stream), { timeout: 20_000 }).toContain(`${marker}-live`);
			} finally {
				await stream.close();
			}
		});

		test("tail=0 sends only the lines written after opening", async ({ page }) => {
			const [container] = appContainers(appId);
			const marker = uniqueMarker("tail");
			logFromContainer(container.id, `${marker}-old`);

			const stream = await openEventStream(
				page,
				`${containerPath(container.id)}/logs/stream?tail=0`,
			);
			try {
				// The agent may attach to the log a moment after the stream was opened
				let written = 0;
				await expect
					.poll(
						async () => {
							logFromContainer(container.id, `${marker}-new-${written++}`);
							return (await texts(stream)).some((text) => text.startsWith(`${marker}-new-`));
						},
						{ timeout: 20_000, intervals: [500] },
					)
					.toBe(true);
				expect(await texts(stream)).not.toContain(`${marker}-old`);
			} finally {
				await stream.close();
			}
		});

		test("the stats are sampled", async ({ page }) => {
			const [container] = appContainers(appId);

			const stream = await openEventStream(page, `${containerPath(container.id)}/stats/stream`);
			try {
				await expect
					.poll(async () => (await stream.events()).some((event) => event.name === "stats"), {
						timeout: 20_000,
					})
					.toBe(true);

				const sample = (await stream.events()).find((event) => event.name === "stats")?.data;
				expect(sample.timestampMs).toBeGreaterThan(0);
				expect(sample.cpuPercent).toBeGreaterThanOrEqual(0);
				expect(sample.memUsageBytes).toBeGreaterThan(0);
				expect(sample.memLimitBytes).toBeGreaterThan(0);
				expect(sample.pids).toBeGreaterThanOrEqual(1);
				expect(sample.onlineCpus).toBeGreaterThanOrEqual(1);
				expect(sample.netRxBytes).toBeGreaterThanOrEqual(0);
				expect(sample.netTxBytes).toBeGreaterThanOrEqual(0);
			} finally {
				await stream.close();
			}
		});

		test("the streams end when the container stops", async ({ page }) => {
			const [container] = appContainers(appId);
			const logs = await openEventStream(page, `${containerPath(container.id)}/logs/stream?tail=0`);
			const stats = await openEventStream(page, `${containerPath(container.id)}/stats/stream`);
			const endOf = async (stream: EventStreamHandle) =>
				(await stream.events()).find((event) => event.name === "end")?.data;

			try {
				await expect
					.poll(async () => (await stats.events()).some((event) => event.name === "stats"), {
						timeout: 20_000,
					})
					.toBe(true);

				stopContainer(container.id);
				await expect
					.poll(() => endOf(stats), { timeout: 30_000 })
					.toEqual({ reason: "container_gone", error: "" });
				await expect
					.poll(() => endOf(logs), { timeout: 30_000 })
					.toEqual({ reason: "container_gone", error: "" });
			} finally {
				await logs.close();
				await stats.close();
				startContainer(container.id);
			}
			await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
		});

		test("the log is downloaded as a text file", async ({ page }) => {
			const [container] = appContainers(appId);
			const marker = uniqueMarker("download");
			logFromContainer(container.id, `${marker}-line`);

			const response = await page.request.get(
				`/api/v1${containerPath(container.id)}/logs/download`,
			);
			expect(response.status()).toBe(200);
			expect(response.headers()["content-type"]).toContain("text/plain");
			expect(response.headers()["content-disposition"]).toMatch(
				/^attachment; filename="?container-[0-9a-f]{12}\.log"?$/,
			);
			expect(await response.text()).toMatch(
				new RegExp(`^\\d{4}-\\d{2}-\\d{2}T[\\d:.]+Z ${marker}-line$`, "m"),
			);
		});

		test("containers of other applications are not found", async ({ page }) => {
			const unknown = containerPath("0123456789abcdef0123456789abcdef");
			for (const route of ["logs/stream", "stats/stream", "logs/download"]) {
				const response = await api(page, "GET", `${unknown}/${route}`);
				expect(response.status, route).toBe(404);
				expect(response.body.error, route).toBe("container not found");

				const malformed = await api(page, "GET", `${containerPath("not-a-container")}/${route}`);
				expect(malformed.status, route).toBe(400);
			}
		});

		test("invalid log options are rejected", async ({ page }) => {
			const [container] = appContainers(appId);
			for (const query of ["tail=abc", "since=yesterday", "follow=maybe"]) {
				const response = await api(
					page,
					"GET",
					`${containerPath(container.id)}/logs/stream?${query}`,
				);
				expect(response.status, query).toBe(400);
			}
		});

		test("tokens can download logs with the inspect scope but not stream", async ({ page }) => {
			const [container] = appContainers(appId);
			const download = `/api/v1${containerPath(container.id)}/logs/download`;
			const streams = ["logs/stream", "stats/stream"].map(
				(route) => `/api/v1${containerPath(container.id)}/${route}`,
			);

			const reader = await createApiTokenInUi(page, TOKEN_NAME, ["application:read"]);
			const readClient = await tokenClient(reader);
			try {
				const denied = await readClient.get(download);
				expect(denied.status()).toBe(403);
				expect((await denied.json()).error).toBe("insufficient permissions");
			} finally {
				await readClient.dispose();
				await deleteApiTokens(page, [TOKEN_NAME]);
			}

			const inspector = await createApiTokenInUi(page, TOKEN_NAME, ["application:inspect"]);
			const inspectClient = await tokenClient(inspector);
			try {
				const marker = uniqueMarker("token");
				logFromContainer(container.id, `${marker}-line`);
				const allowed = await inspectClient.get(download);
				expect(allowed.status()).toBe(200);
				expect(await allowed.text()).toContain(`${marker}-line`);

				// The streams are for the web UI
				for (const stream of streams) {
					const response = await inspectClient.get(stream);
					expect(response.status(), stream).toBe(403);
					expect((await response.json()).error).toBe("this route can't be used with an api token");
				}
			} finally {
				await inspectClient.dispose();
				await deleteApiTokens(page, [TOKEN_NAME]);
			}
		});
	});
});

test.describe("Monitoring page", () => {
	const running = (page: Page) => page.getByText(/^Running · Up /);

	test("shows the container and follows it when it stops", async ({ page }) => {
		const [container] = appContainers(appId);
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");

		await gotoApp(page, `/applications/${appId}/monitoring`);
		await expect(page.getByRole("heading", { name: "Monitoring" })).toBeVisible();
		await expect(
			page.getByRole("tablist", { name: "Container" }).getByRole("tab", { name: "app" }),
		).toHaveAttribute("aria-selected", "true");
		await expect(running(page)).toBeVisible({ timeout: 30_000 });

		// The first sample arrives a couple of seconds after the stream starts
		const title = (name: string) =>
			page
				.locator("[data-slot='card']")
				.filter({ has: page.getByText(name, { exact: true }) })
				.locator("[data-slot='card-title']");
		await expect(title("CPU")).toHaveText(/^\d+(\.\d+)?%$/, { timeout: 30_000 });
		await expect(title("Memory")).toHaveText(/^\d+(\.\d+)? (B|KiB|MiB|GiB)$/);

		const details = page.locator("[data-slot='card']").filter({ hasText: "Digest" });
		await expect(details.getByText(IMAGE, { exact: true })).toBeVisible();
		await expect(details.getByText(container.id.slice(0, 12), { exact: true })).toBeVisible();

		stopContainer(container.id);
		try {
			await expect(page.getByText(/^Exited · /)).toBeVisible({ timeout: 30_000 });
			await expect(running(page)).toHaveCount(0);
		} finally {
			startContainer(container.id);
		}

		await expect(running(page)).toBeVisible({ timeout: 30_000 });
	});

	test("shows the live logs and the inspect data without secrets", async ({ page }) => {
		const [container] = appContainers(appId);
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
		await gotoApp(page, `/applications/${appId}/monitoring`);

		const logs = page.getByRole("log", { name: "Logs" });
		await expect(logs).toBeVisible();
		await expect(page.getByText("Live", { exact: true })).toBeVisible({ timeout: 30_000 });
		const marker = `e2e-monitoring-${Date.now()}`;
		logFromContainer(container.id, marker);
		await expect(logs).toContainText(marker, { timeout: 30_000 });

		await page.getByRole("tab", { name: "Inspect" }).click();
		const inspect = page.locator("[data-slot='code-block']");
		await expect(inspect).toContainText('"Image"', { timeout: 30_000 });
		await expect(inspect).toContainText("[redacted]");
		await expect(inspect).not.toContainText("APP_VERSION");
		await expect(inspect).not.toContainText(CREDENTIAL_LABEL_VALUE);
	});
});

test.describe("Service actions", () => {
	const healthBadge = (page: Page, label: string) => page.getByText(label, { exact: true });

	async function runServiceAction(page: Page, action: RegExp) {
		await page.getByRole("button", { name: "Services", exact: true }).click();
		await page.getByRole("menuitem", { name: action }).click();
	}

	test("stop, start and restart the only service without recreating it", async ({ page }) => {
		const [container] = appContainers(appId);
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
		const eventCount = (await applicationEvents(page, appId)).length;
		await gotoApp(page, `/applications/${appId}/details`);

		await runServiceAction(page, /^Stop/);
		// The application has a single service, so there is nothing to select
		await expect(page.getByText("Services stopped")).toBeVisible({ timeout: 30_000 });
		await expect(page.getByRole("dialog", { name: "Stop services" })).toHaveCount(0);
		expect(inspectContainer(container.id).state).toBe("exited");
		await expect(healthBadge(page, "Stopped")).toBeVisible({ timeout: 30_000 });

		await runServiceAction(page, /^Start/);
		await expect(page.getByText("Services started")).toBeVisible({ timeout: 30_000 });
		expect(inspectContainer(container.id).state).toBe("running");
		await expect(healthBadge(page, "Healthy")).toBeVisible({ timeout: 30_000 });

		const startedAt = inspectContainer(container.id).startedAt;
		await runServiceAction(page, /^Restart/);
		await expect(page.getByText("Services restarted")).toBeVisible({ timeout: 30_000 });
		expect(inspectContainer(container.id).startedAt).not.toBe(startedAt);

		expect(appContainers(appId).map((item) => item.id)).toEqual([container.id]);
		// Neither a Git sync nor an image pull ran
		expect(await applicationEvents(page, appId)).toHaveLength(eventCount);
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
	});

	test("rejects a service that is not part of the application", async ({ page }) => {
		const { status, body } = await api(page, "POST", `/applications/${appId}/services/stop`, {
			services: ["db"],
		});
		expect(status).toBe(502);
		expect(JSON.stringify(body)).toContain("The application has no service");
		expect(appContainers(appId)[0].state).toBe("running");
	});
});

test.describe("Rollback", () => {
	const shortSha = (sha: string) => sha.slice(0, 7);
	let goodSha = "";

	async function rolledBackTo(page: Page, sha: string, source: string) {
		await waitForApplication(
			page,
			appId,
			(app) => !!app.rolledBackAt && app.syncStatus === "out_of_sync" && app.commit === sha,
		);
		await expect
			.poll(
				async () =>
					(await applicationEvents(page, appId)).find(
						(event) => event.type === "rollback" && event.source === source,
					)?.status,
				{ timeout: 60_000 },
			)
			.toBe("succeeded");
		await waitForApplication(page, appId, (app) => app.syncStatus === "out_of_sync");
	}

	test("enable automatic rollback on its settings page", async ({ page }) => {
		goodSha = (await getApplication(page, appId)).commit;
		await gotoApp(page, `/applications/${appId}/settings/rollback`);
		const toggle = page.getByRole("switch", { name: "Automatic rollback" });
		await expect(toggle).not.toBeChecked();

		await toggle.click();
		await expect(page.getByRole("checkbox", { name: "Deploy fails" })).toBeChecked();
		await expect(page.getByRole("checkbox", { name: "Unhealthy within" })).toBeChecked();
		await expect(
			page.getByRole("checkbox", { name: "Pause auto-sync after rollback" }),
		).toBeChecked();
		await page.locator("#healthTimeoutMinutes").fill("1");
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expect(page.getByText("Application updated")).toBeVisible();

		const { rollback } = await getApplication(page, appId);
		expect(rollback).toEqual({
			enabled: true,
			onDeployFailure: true,
			onUnhealthy: true,
			healthTimeoutSeconds: 60,
			pauseAutoSync: true,
		});
	});

	test("a failed deployment is rolled back", async ({ page }) => {
		const broken = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(7, UNPULLABLE_IMAGE) },
			message: "Break the image again",
		});

		await syncRepositoryInUi(page);

		await rolledBackTo(page, broken.sha, "deployment_failure");
		await expectEvent(page, "manual", broken.sha, "failed");
		await expect.poll(runningVersion, { timeout: 30_000 }).toBe("6");
		const app = await getApplication(page, appId);
		expect(app.rolledBackCommit).toBe(goodSha);
		expect(app.autoSyncPaused).toBe(true);

		await gotoApp(page, `/applications/${appId}/details`);
		await expect(page.getByText("Rolled back — out of sync with Git")).toBeVisible();
		await expect(
			page.getByText(`Running ${shortSha(goodSha)}, desired ${shortSha(broken.sha)}.`),
		).toBeVisible();
		await expect(page.getByText(/^Rolled back after: /)).toBeVisible();

		await gotoApp(page, `/applications/${appId}/history`);
		const rollback = page
			.getByRole("listitem")
			.filter({ hasText: `Automatic rollback to ${shortSha(goodSha)}` })
			.first();
		await expect(rollback).toContainText("Rolled back");
		await expect(rollback).toContainText("Failed deployment");
		await expect(page.getByText("Current", { exact: true })).toBeVisible();

		await gotoApp(page, "/");
		await expect(page.getByText(`Rolled back to ${shortSha(goodSha)}`)).toBeVisible();
	});

	test("resume auto-sync from the banner", async ({ page }) => {
		const { commit: desired } = await getApplication(page, appId);
		await gotoApp(page, `/applications/${appId}/history`);
		await expect(page.getByText("Auto-sync is paused until you resume it.")).toBeVisible();

		await page.getByRole("button", { name: "Resume auto-sync" }).click();

		await expect(
			page.getByText(`Auto-sync skips ${shortSha(desired)} until a new commit arrives.`),
		).toBeVisible();
		await expect(page.getByRole("button", { name: "Resume auto-sync" })).toHaveCount(0);
		const app = await getApplication(page, appId);
		expect(app.autoSyncPaused).toBe(false);
		expect(app.rolledBackAt).toBeTruthy();
	});

	test("an unhealthy deployment is rolled back", async ({ page }) => {
		const unhealthy = await commit(REPO, {
			files: { [COMPOSE_PATH]: unhealthyComposeFile(8) },
			message: "Never become healthy",
		});

		await syncRepositoryInUi(page);

		await rolledBackTo(page, unhealthy.sha, "health_check");
		const failed = eventFor(await applicationEvents(page, appId), "manual", unhealthy.sha);
		expect(failed?.status).toBe("failed");
		expect(failed?.errorMessage).toMatch(/^health check failed: application was unhealthy/);
		await expect.poll(runningVersion, { timeout: 30_000 }).toBe("6");
		await waitForApplication(page, appId, (app) => app.healthStatus === "healthy");
	});

	test("deploying a fix ends the rollback", async ({ page }) => {
		const fixed = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(9) },
			message: "Become healthy again",
		});

		await syncRepositoryInUi(page);

		await expect.poll(runningVersion, { timeout: 60_000 }).toBe("9");
		await waitForApplication(
			page,
			appId,
			(app) => app.commit === fixed.sha && !app.rolledBackAt && app.syncStatus === "synced",
		);
		// The deployment completes once it stayed healthy for the configured minute
		await gotoApp(page, `/applications/${appId}/history`);
		await expect(
			page
				.getByRole("listitem")
				.filter({ hasText: shortSha(fixed.sha) })
				.first(),
		).toContainText("Verifying health");
		await expect(page.getByText("Rolled back — out of sync with Git")).toHaveCount(0);
	});

	test("roll back manually from the history", async ({ page }) => {
		const { commit: desired } = await getApplication(page, appId);
		await gotoApp(page, `/applications/${appId}/history`);
		const target = page
			.getByRole("listitem")
			.filter({ has: page.getByRole("button", { name: "Roll back" }) })
			.first();
		await target.getByRole("button", { name: "Roll back" }).click();
		await page.getByRole("dialog").getByRole("button", { name: "Roll back" }).click();
		await expect(page.getByText("Rollback started")).toBeVisible();

		await waitForApplication(page, appId, (app) => !!app.rolledBackAt && app.autoSyncPaused);
		await expect.poll(runningVersion, { timeout: 60_000 }).toBe("6");
		const rollback = (await applicationEvents(page, appId)).find(
			(event) => event.type === "rollback",
		);
		expect(rollback).toMatchObject({ source: "manual", status: "succeeded" });

		await gotoApp(page, `/applications/${appId}/details`);
		await expect(page.getByText(`desired ${shortSha(desired)}`)).toBeVisible();
		// The earlier failure is not the reason for a manual rollback
		await expect(page.getByText(/^Rolled back after: /)).toHaveCount(0);
		await page.getByRole("button", { name: "Retry deploy" }).click();
		await expect.poll(runningVersion, { timeout: 60_000 }).toBe("9");
		await waitForApplication(page, appId, (app) => !app.rolledBackAt && app.commit === desired);
		await expect(page.getByText("Rolled back — out of sync with Git")).toHaveCount(0);
	});

	test("disable automatic rollback", async ({ page }) => {
		await gotoApp(page, `/applications/${appId}/settings/rollback`);
		await expect(page.getByRole("switch", { name: "Automatic rollback" })).toBeChecked();
		// Enabled, it needs a reason to roll back
		await page.getByRole("checkbox", { name: "Deploy fails" }).click();
		await page.getByRole("checkbox", { name: "Unhealthy within" }).click();
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expect(page.getByText("Choose at least one reason to roll back.")).toBeVisible();
		expect((await getApplication(page, appId)).rollback.onDeployFailure).toBe(true);

		await page.getByRole("switch", { name: "Automatic rollback" }).click();
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expect(page.getByText("Application updated")).toBeVisible();
		expect((await getApplication(page, appId)).rollback.enabled).toBe(false);
	});

	test("a failed deployment is not rolled back while automatic rollback is off", async ({
		page,
	}) => {
		const rollbacks = async () =>
			(await applicationEvents(page, appId)).filter((event) => event.type === "rollback").length;
		const rollbacksBefore = await rollbacks();
		const broken = await commit(REPO, {
			files: { [COMPOSE_PATH]: composeFile(13, UNPULLABLE_IMAGE) },
			message: "Break the image without automatic rollback",
		});

		await syncRepositoryInUi(page);

		await expectEvent(page, "manual", broken.sha, "failed");
		const app = await waitForApplication(
			page,
			appId,
			(app) => app.commit === broken.sha && app.syncStatus === "out_of_sync",
		);
		expect(app.rolledBackAt).toBeNull();
		expect(await rollbacks()).toBe(rollbacksBefore);
		expect(runningVersion()).toBe("9");
	});

	test("a rollback restores a local image by its ID", async ({ page }) => {
		// A local image has no registry digest, so the rollback pins it by ID
		const localImage = "orca-e2e-local/rollback:latest";
		const runningImage = () => {
			const containers = appContainers(appId);
			return containers.length === 1 ? containerImageId(containers[0].id) : undefined;
		};
		try {
			const firstId = createLocalImage(IMAGE, localImage, "orca-e2e=first");
			const first = await commit(REPO, {
				files: { [COMPOSE_PATH]: composeFile(10, localImage) },
				message: "Run a local image",
			});
			await syncRepositoryInUi(page);
			await expectRedeployed(page, 10, first.sha);
			expect(runningImage()).toBe(firstId);

			// The tag moves to another image, which the next deployment runs
			const secondId = createLocalImage(IMAGE, localImage, "orca-e2e=second");
			expect(secondId).not.toBe(firstId);
			const second = await commit(REPO, {
				files: { [COMPOSE_PATH]: composeFile(11, localImage) },
				message: "Run the retagged local image",
			});
			await syncRepositoryInUi(page);
			await expectRedeployed(page, 11, second.sha);
			expect(runningImage()).toBe(secondId);

			await gotoApp(page, `/applications/${appId}/history`);
			const target = page
				.getByRole("listitem")
				.filter({ hasText: shortSha(first.sha) })
				.filter({ has: page.getByRole("button", { name: "Roll back" }) })
				.first();
			await target.getByRole("button", { name: "Roll back" }).click();
			await page.getByRole("dialog").getByRole("button", { name: "Roll back" }).click();
			await expect(page.getByText("Rollback started")).toBeVisible();

			await waitForApplication(page, appId, (app) => !!app.rolledBackAt);
			await expect.poll(runningVersion, { timeout: 60_000 }).toBe("10");
			expect(runningImage()).toBe(firstId);

			// Back to the regular image, so the local one can be removed
			const regular = await commit(REPO, {
				files: { [COMPOSE_PATH]: composeFile(12) },
				message: "Run the regular image again",
			});
			await gotoApp(page, `/applications/${appId}/details`);
			await page.getByRole("button", { name: "Resume auto-sync" }).click();
			await syncRepositoryInUi(page);
			await expectRedeployed(page, 12, regular.sha);
			await waitForApplication(page, appId, (app) => !app.rolledBackAt);
		} finally {
			removeImages(localImage);
		}
	});
});

test.describe("Move and rename", () => {
	const deployPrompt = (page: Page) =>
		page.locator("[data-slot='toast']", { hasText: DEPLOY_PROMPT });

	async function openGeneralSettings(page: Page, name: string) {
		await page.goto(`/applications/${moveAppId}/settings/general`);
		// The form is filled once the application has loaded
		await expect(page.locator("#name")).toHaveValue(name);
	}

	test("renaming the application removes the old compose project", async ({ page }) => {
		({ appId: moveAppId } = await deployInSeparateRepository(page, MOVE_REPO, MOVE_APP_NAME));
		const oldProject = composeProject(moveAppId)!;
		expect(oldProject).toBe("e2e-move-app");
		expect(deploymentDirExists(oldProject)).toBe(true);

		await openGeneralSettings(page, MOVE_APP_NAME);
		await page.locator("#name").fill(RENAMED_APP_NAME);
		await page.getByRole("button", { name: "Save Changes" }).click();

		// The hub answers after the agent removed the old project
		await expect(deployPrompt(page)).toBeVisible({ timeout: 30_000 });
		expect(appContainers(moveAppId)).toHaveLength(0);
		expect(deploymentDirExists(oldProject)).toBe(false);

		await deployPrompt(page).getByRole("button", { name: "Deploy" }).click();
		await expect(page.getByText("Deployment started")).toBeVisible();
		await waitForApplication(
			page,
			moveAppId,
			(app) =>
				app.name === RENAMED_APP_NAME &&
				app.syncStatus === "synced" &&
				app.healthStatus === "healthy",
		);
		await expect.poll(() => appContainers(moveAppId).length, { timeout: 30_000 }).toBe(1);
		const newProject = composeProject(moveAppId)!;
		expect(newProject).toBe("e2e-moved-app");
		expect(deploymentDirExists(newProject)).toBe(true);
		expect(deploymentDirExists(oldProject)).toBe(false);
	});

	test("moving the application to another agent removes it from the old one", async ({ page }) => {
		const created = await api(page, "POST", "/agents", { name: MOVE_TARGET_AGENT_NAME });
		expect(created.status).toBe(201);
		moveTargetAgent = created.body as ApiAgent;
		const project = composeProject(moveAppId)!;

		await openGeneralSettings(page, RENAMED_APP_NAME);
		await selectOption(page, page.locator("#agent-select"), MOVE_TARGET_AGENT_NAME);
		await page.getByRole("button", { name: "Save Changes" }).click();

		await expect(deployPrompt(page)).toBeVisible({ timeout: 30_000 });
		expect((await getApplication(page, moveAppId)).agentId).toBe(moveTargetAgent.id);
		expect(appContainers(moveAppId)).toHaveLength(0);
		expect(deploymentDirExists(project)).toBe(false);

		// The target agent never connected, so it can't undeploy and moving back is blocked
		await openGeneralSettings(page, RENAMED_APP_NAME);
		await selectOption(page, page.locator("#agent-select"), AGENT_NAME);
		await page.getByRole("button", { name: "Save Changes" }).click();
		await expect(page.getByText(/agent is offline; cannot move or rename application/)).toBeVisible(
			{
				timeout: 30_000,
			},
		);
		expect((await getApplication(page, moveAppId)).agentId).toBe(moveTargetAgent.id);

		// Deleting the agent removes its applications
		expect((await api(page, "DELETE", `/agents/${moveTargetAgent.id}`)).status).toBe(200);
		moveTargetAgent = undefined;
		expect((await api(page, "GET", `/applications/${moveAppId}`)).status).toBe(404);
	});
});

test.describe("Compose security policy", () => {
	test.beforeAll(async ({ browser }) => {
		const context = await newAuthenticatedContext(browser);
		try {
			const page = await context.newPage();
			const files = Object.fromEntries([
				...rejectedCases.map(({ name, compose }) => [policyPath(name), compose]),
				[policyPath(SAFE_NAME), safeCompose],
			]);
			policyRepo = await seedRepository(page, POLICY_REPO, {}, { branches: { main: { files } } });
		} finally {
			await context.close();
		}
	});

	async function createPolicyApplication(page: Page, name: string) {
		const created = await api(page, "POST", "/applications", {
			name,
			repositoryId: policyRepo!.id,
			agentId: agent.id,
			branch: "main",
			path: policyPath(name),
		});
		expect(created.status).toBe(201);
		const id = created.body.id as string;
		policyAppIds.set(name, id);
		return id;
	}

	for (const { title, name, project, violation } of rejectedCases) {
		test(`rejects ${title}`, async ({ page }) => {
			const id = await createPolicyApplication(page, name);

			const failed = await waitForApplication(
				page,
				id,
				(app) => app.syncStatus === "out_of_sync" && !!app.lastSyncError,
			);
			expect(failed.lastSyncError).toContain(POLICY_ERROR);
			expect(failed.lastSyncError).toContain(violation);
			expect(failed.lastSyncedAt).toBeNull();

			await expect
				.poll(async () => (await applicationEvents(page, id)).map((event) => event.status), {
					timeout: 30_000,
				})
				.toEqual(["failed"]);
			const [event] = await applicationEvents(page, id);
			expect(event).toMatchObject({ type: "deployment", source: "application_created" });
			expect(event.errorMessage).toContain(POLICY_ERROR);
			expect(event.errorMessage).toContain(violation);

			// The agent labels containers only after the policy ran, so look at the compose project
			expect(projectContainers(project)).toHaveLength(0);
			expect(appContainers(id)).toHaveLength(0);
		});
	}

	test("shows the rejection on the application", async ({ page }) => {
		const [{ name, violation }] = rejectedCases;
		const id = policyAppIds.get(name)!;

		await gotoApp(page, `/applications/${id}/details`);
		await expect(page.getByText("Sync failed")).toBeVisible();
		await expect(page.getByText("Out of Sync", { exact: true })).toBeVisible();
		await expect(page.getByText(violation, { exact: false })).toBeVisible();

		await gotoApp(page, `/applications/${id}/history`);
		const item = page.getByRole("listitem").filter({ hasText: "Application created" });
		await expect(item).toHaveCount(1);
		await expect(item).toContainText("Failed");
	});

	test("a named volume and a bind mount inside the deployment still deploy", async ({ page }) => {
		const id = await createPolicyApplication(page, SAFE_NAME);

		// Settling on any result makes a rejection show up as the error instead of a timeout
		const deployed = await waitForApplication(
			page,
			id,
			(app) => app.syncStatus === "synced" || !!app.lastSyncError,
		);
		expect(deployed.lastSyncError).toBeUndefined();
		expect(deployed.syncStatus).toBe("synced");
		await expect.poll(() => appContainers(id).length, { timeout: 30_000 }).toBe(1);
		const [container] = appContainers(id);
		expect(container.state).toBe("running");
		expect(composeProject(id)).toBe(SAFE_PROJECT);

		const mounts = containerMounts(container.id);
		expect(mounts).toHaveLength(2);
		expect(mounts.find((mount) => mount.Destination === "/named")).toMatchObject({
			Type: "volume",
			Name: SAFE_VOLUME,
		});
		const bind = mounts.find((mount) => mount.Destination === "/bound");
		expect(bind?.Type).toBe("bind");
		// The agent translates the path inside its container to the one on the Docker host
		expect(bind?.Source).toMatch(new RegExp(`/${SAFE_PROJECT}/bound/data$`));

		await expect
			.poll(() => execInContainer(container.id, ["cat", "/named/file"]), { timeout: 15_000 })
			.toBe("named");
		expect(execInContainer(container.id, ["cat", "/bound/file"])).toBe("bind");

		const events = await applicationEvents(page, id);
		expect(events).toHaveLength(1);
		expect(events[0]).toMatchObject({ type: "deployment", status: "succeeded" });
	});

	test("redeploys through a directory restricted to an application user", async ({ page }) => {
		const id = policyAppIds.get(SAFE_NAME)!;
		const parent = `/deployments/${SAFE_PROJECT}/bound`;
		const restrict = runWithAgentVolumes([
			"sh",
			"-ec",
			`chown 1234:1234 ${parent}; chmod 700 ${parent}`,
		]);
		expect(restrict.status, restrict.stderr).toBe(0);
		try {
			const before = (await applicationEvents(page, id)).length;
			expect((await api(page, "POST", `/applications/${id}/deploy`)).status).toBe(202);
			await expect
				.poll(async () => (await applicationEvents(page, id)).length, { timeout: 60_000 })
				.toBe(before + 1);
			await expect
				.poll(async () => (await applicationEvents(page, id))[0].status, { timeout: 60_000 })
				.toBe("succeeded");
			expect((await getApplication(page, id)).lastSyncError).toBeUndefined();
		} finally {
			const restore = runWithAgentVolumes([
				"sh",
				"-ec",
				`chmod 755 ${parent}; chown 0:0 ${parent}`,
			]);
			expect(restore.status, restore.stderr).toBe(0);
		}
	});
});

test.describe("Deployment notifications", () => {
	let notifications: Record<string, ApiNotification> = {};
	let failingAppId = "";

	test.beforeAll(async () => {
		for (const hook of NOTIFY_HOOKS) {
			await setStatus(hook, 200);
		}
	});

	test.afterAll(async ({ browser }) => {
		const context = await newAuthenticatedContext(browser);
		try {
			const page = await context.newPage();
			await deleteNotifications(
				page,
				Object.values(notifications).map((notification) => notification.id),
			);
		} catch {
			// The notifications are only assigned to applications that are removed anyway
		} finally {
			await context.close();
			removeApplicationContainers(failingAppId);
		}
	});

	async function deployManually(page: Page) {
		const succeeded = async () =>
			(await applicationEvents(page, appId)).filter(
				(event) => event.source === "manual" && event.status === "succeeded",
			).length;
		const before = await succeeded();
		const response = await api(page, "POST", `/applications/${appId}/deploy`);
		expect(response.status).toBe(202);
		await expect.poll(succeeded, { timeout: 60_000 }).toBe(before + 1);
		await waitForApplication(page, appId, (app) => app.syncStatus === "synced");
	}

	async function expectNoMessages(...hooks: string[]) {
		// Notifications are sent one after another, so the others had their chance by now
		for (const hook of hooks) {
			expect(await receivedRequests(hook), hook).toHaveLength(0);
		}
	}

	test("creates the notifications", async ({ page }) => {
		const webhook = (name: string, hook: string, extra: Record<string, unknown>) =>
			createNotification(page, {
				name,
				type: "webhook",
				config: JSON.stringify({ webhookUrl: hookUrl(hook) }),
				...extra,
			});

		notifications = {
			[SUCCESS_HOOK]: await webhook("E2E Deploy Success", SUCCESS_HOOK, {
				events: ["application.deployment.succeeded"],
				allApplications: true,
			}),
			[FAILURE_HOOK]: await webhook("E2E Deploy Failure", FAILURE_HOOK, {
				events: ["application.deployment.failed"],
				allApplications: true,
			}),
			[SCOPED_HOOK]: await createNotification(page, {
				name: "E2E Deploy Scoped",
				type: "custom",
				config: `generic://host.docker.internal:${new URL(hookUrl(SCOPED_HOOK)).port}/hooks/${SCOPED_HOOK}?disabletls=yes&template=json`,
				events: DEPLOYMENT_EVENTS,
				applicationIds: [appId],
			}),
			[DISABLED_HOOK]: await webhook("E2E Deploy Disabled", DISABLED_HOOK, {
				events: DEPLOYMENT_EVENTS,
				allApplications: true,
				enabled: false,
			}),
		};
		expect(notifications[SCOPED_HOOK].applicationIds).toEqual([appId]);

		// Creating verifies the config with a test message, even for a disabled notification
		for (const hook of NOTIFY_HOOKS) {
			expect(await receivedRequests(hook), hook).toHaveLength(1);
			await clearRequests(hook);
		}
	});

	test("a successful deployment is sent to the subscribed notifications", async ({ page }) => {
		await deployManually(page);

		const message = `Success: deployment succeeded for ${APP_NAME}`;
		expect(await waitForMessages(SUCCESS_HOOK, 1)).toEqual([message]);
		expect(await waitForMessages(SCOPED_HOOK, 1)).toEqual([message]);
		const [request] = await receivedRequests(SUCCESS_HOOK);
		expect(request.method).toBe("POST");
		expect(request.headers["content-type"]).toContain("application/json");

		// Not subscribed to the event, or disabled
		await expectNoMessages(FAILURE_HOOK, DISABLED_HOOK);
		expect((await getNotification(page, "E2E Deploy Success"))!.status).toBe("success");
	});

	test("a failed deployment is sent to the subscribed notifications", async ({ page }) => {
		for (const hook of NOTIFY_HOOKS) {
			await clearRequests(hook);
		}
		const notifyRepo = await seedRepository(
			page,
			NOTIFY_REPO,
			{},
			{ branches: { main: { files: { "compose.yaml": composeFile(1, UNPULLABLE_IMAGE) } } } },
		);
		const created = await api(page, "POST", "/applications", {
			name: NOTIFY_APP_NAME,
			repositoryId: notifyRepo.id,
			agentId: agent.id,
			branch: "main",
			path: "compose.yaml",
		});
		expect(created.status).toBe(201);
		failingAppId = created.body.id as string;
		await waitForApplication(
			page,
			failingAppId,
			(app) => app.syncStatus === "out_of_sync" && !!app.lastSyncError,
		);

		expect(await waitForMessages(FAILURE_HOOK, 1)).toEqual([
			`Error: deployment failed for ${NOTIFY_APP_NAME}`,
		]);
		// The scoped notification only covers the first application
		await expectNoMessages(SUCCESS_HOOK, SCOPED_HOOK, DISABLED_HOOK);
	});

	test("editing a notification changes what it receives", async ({ page }) => {
		// Dropping the event stops the delivery, enabling the disabled notification starts it
		await clearRequests(SUCCESS_HOOK);
		await clearRequests(DISABLED_HOOK);
		const update = (id: string, body: Record<string, unknown>) =>
			api(page, "PUT", `/notifications/${id}`, {
				enabled: true,
				allApplications: true,
				allAgents: false,
				allRepositories: false,
				events: DEPLOYMENT_EVENTS,
				...body,
			});

		expect(
			(await update(notifications[SUCCESS_HOOK].id, { events: ["agent.offline"] })).status,
		).toBe(200);
		expect((await update(notifications[DISABLED_HOOK].id, {})).status).toBe(200);

		await deployManually(page);

		const message = `Success: deployment succeeded for ${APP_NAME}`;
		expect(await waitForMessages(DISABLED_HOOK, 1)).toEqual([message]);
		await expectNoMessages(SUCCESS_HOOK);
	});

	test("a failing receiver marks the notification as failed until it recovers", async ({
		page,
	}) => {
		await setStatus(DISABLED_HOOK, 500);
		try {
			await deployManually(page);
			await expect
				.poll(async () => (await getNotification(page, "E2E Deploy Disabled"))!.status, {
					timeout: 30_000,
				})
				.toBe("error");

			await gotoApp(page, "/notifications");
			await expect(
				page.locator("[data-slot='card']", { hasText: "E2E Deploy Disabled" }).getByText("Error", {
					exact: true,
				}),
			).toBeVisible();
		} finally {
			await setStatus(DISABLED_HOOK, 200);
		}

		await deployManually(page);
		await expect
			.poll(async () => (await getNotification(page, "E2E Deploy Disabled"))!.status, {
				timeout: 30_000,
			})
			.toBe("success");
	});
});

test.describe("Removal", () => {
	test("delete the application in the UI", async ({ page }) => {
		await gotoApp(page, `/applications/${appId}/settings/general`);
		await page.getByRole("button", { name: "Delete", exact: true }).click();
		await page.getByRole("dialog").getByRole("button", { name: "Proceed" }).click();

		// The hub answers after the agent removed the containers
		await expect(page.getByText(`Application ${APP_NAME} deleted successfully`)).toBeVisible({
			timeout: 30_000,
		});
		await expect(page).toHaveURL("/applications");
		await expect(applicationListEntry(page, APP_NAME)).toHaveCount(0);

		expect((await listApplications(page)).find((item) => item.id === appId)).toBeUndefined();
		expect((await api(page, "GET", `/applications/${appId}`)).status).toBe(404);
		expect(appContainers(appId)).toHaveLength(0);
		expect(deploymentDirExists(project)).toBe(false);
	});

	test("deleting the repository is blocked while the agent is offline", async ({ page }) => {
		const { repo: offlineRepo, appId: id } = await deployInSeparateRepository(
			page,
			OFFLINE_REPO,
			OFFLINE_APP_NAME,
		);
		offlineAppId = id;

		stopAgent();
		await expect
			.poll(async () => (await getAgent(page)).status, { timeout: 30_000 })
			.toBe("offline");
		try {
			await deleteRepositoryInUi(page, OFFLINE_REPO);
			await expect(page.getByText(/agent is offline/)).toBeVisible();

			expect((await api(page, "GET", `/repositories/${offlineRepo.id}`)).status).toBe(200);
			expect((await api(page, "GET", `/applications/${offlineAppId}`)).status).toBe(200);
			expect(appContainers(offlineAppId)).toHaveLength(1);
		} finally {
			startAgent({ hubUrl: HUB_WS_URL, authToken: agent.authToken });
		}
		await expect
			.poll(async () => (await getAgent(page)).status, { timeout: 60_000 })
			.toBe("online");

		// Once the agent is back, the same delete goes through and cleans up
		await deleteRepositoryInUi(page, OFFLINE_REPO);
		await expect(page.getByText(`Repository ${OFFLINE_REPO} deleted successfully`)).toBeVisible({
			timeout: 30_000,
		});
		expect((await api(page, "GET", `/applications/${offlineAppId}`)).status).toBe(404);
		expect(appContainers(offlineAppId)).toHaveLength(0);
	});

	test("deleting the repository deletes its applications", async ({ page }) => {
		const { appId: id } = await deployInSeparateRepository(page, CASCADE_REPO, CASCADE_APP_NAME);
		cascadeAppId = id;
		const cascadeProject = composeProject(cascadeAppId)!;
		expect(deploymentDirExists(cascadeProject)).toBe(true);

		await gotoApp(page, "/applications");
		await expect(applicationListEntry(page, CASCADE_APP_NAME)).toBeVisible();
		await deleteRepositoryInUi(page, CASCADE_REPO);
		// The hub answers after the agent removed the containers
		await expect(page.getByText(`Repository ${CASCADE_REPO} deleted successfully`)).toBeVisible({
			timeout: 30_000,
		});

		expect((await api(page, "GET", `/applications/${cascadeAppId}`)).status).toBe(404);
		await gotoApp(page, "/applications");
		await expect(applicationListEntry(page, CASCADE_APP_NAME)).toHaveCount(0);

		expect(appContainers(cascadeAppId)).toHaveLength(0);
		expect(deploymentDirExists(cascadeProject)).toBe(false);
	});
});

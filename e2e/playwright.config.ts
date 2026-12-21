import { defineConfig, devices } from "@playwright/test";
import {
	CLI_URL,
	DEMO_URL,
	GITEA_MOCK_CONTROL_URL,
	OIDC_MOCK_CONTROL_URL,
	RECEIVER_MOCK_CONTROL_URL,
	UPDATE_URL,
} from "./tests/const.ts";

const skipBuild = ["1", "true"].includes(process.env.E2E_SKIP_BUILD ?? "");

const authenticated = {
	...devices["Desktop Chrome"],
	storageState: "playwright/.auth/user.json",
};

// These files share the single agent container, restart the hub or change data other tests
// count, so they must not overlap with other tests and run one after another after everything else
const sharedInfrastructure = /(agent|applications|images|env|users|roles)\.test\.ts$/;
// Starts its own hub in demo mode and doesn't use the login of the setup project
const demoTests = /demo\.test\.ts$/;
// Starts its own hub with a persistent data volume to test CLI commands
const cliTests = /cli\.test\.ts$/;
const agentUpdateTests = /agent-update\.test\.ts$/;
// CI runs them in a separate job with its own hub, so they don't have to wait for the other tests
const separateSharedInfrastructure = ["1", "true"].includes(
	process.env.E2E_SEPARATE_SHARED_INFRASTRUCTURE ?? "",
);
const compose = "docker compose -f docker-compose.e2e.yml";
// CI loads cached images before Playwright starts; local runs still build them.
const buildImages = skipBuild ? "" : `${compose} --profile agent build && `;

export default defineConfig({
	testDir: "./tests",
	fullyParallel: false,
	/* Fail the build on CI if you accidentally left test.only in the source code. */
	forbidOnly: !!process.env.CI,
	retries: process.env.CI ? 2 : 0,
	workers: process.env.CI ? 1 : undefined,
	reporter: [["html", { open: "never" }]],
	use: {
		baseURL: "http://localhost:8090",
		launchOptions: { args: ["--host-resolver-rules=MAP host.docker.internal 127.0.0.1"] },

		/* A first failure has no trace otherwise, which makes flaky failures on CI hard to debug. See https://playwright.dev/docs/trace-viewer */
		trace: "retain-on-failure",
	},
	projects: [
		{ name: "setup", testMatch: /.*\.setup\.ts/ },
		{
			name: "chromium",
			testIgnore: [sharedInfrastructure, demoTests, cliTests, agentUpdateTests],
			use: authenticated,
			dependencies: ["setup"],
		},
		{
			name: "demo",
			testMatch: demoTests,
			use: { ...devices["Desktop Chrome"], baseURL: DEMO_URL },
		},
		{
			name: "cli",
			testMatch: cliTests,
			use: { ...devices["Desktop Chrome"], baseURL: CLI_URL },
		},
		{
			name: "agent-update",
			testMatch: agentUpdateTests,
			use: { ...devices["Desktop Chrome"], baseURL: UPDATE_URL },
		},
		{
			name: "agent",
			testMatch: /agent\.test\.ts$/,
			use: authenticated,
			dependencies: [separateSharedInfrastructure ? "setup" : "chromium"],
		},
		{
			name: "applications",
			testMatch: /applications\.test\.ts$/,
			use: authenticated,
			dependencies: ["agent"],
		},
		{
			name: "images",
			testMatch: /images\.test\.ts$/,
			use: authenticated,
			dependencies: ["applications"],
		},
		{
			name: "env",
			testMatch: /env\.test\.ts$/,
			use: authenticated,
			dependencies: ["images"],
		},
		{
			name: "users",
			testMatch: /users\.test\.ts$/,
			use: authenticated,
			dependencies: [separateSharedInfrastructure ? "chromium" : "env"],
		},
		{
			name: "roles",
			testMatch: /roles\.test\.ts$/,
			use: authenticated,
			dependencies: ["users"],
		},
	],

	globalTeardown: "./global-teardown.ts",

	webServer: [
		{
			command: `${buildImages}${compose} up --force-recreate --no-build hub`,
			url: "http://localhost:8090/api/v1/health",
			timeout: 6 * 60 * 1000, // 6 minutes
			reuseExistingServer: false,
			stdout: "pipe",
			stderr: "pipe",
		},
		{
			command: "node mock/gitea/app.ts",
			url: `${GITEA_MOCK_CONTROL_URL}/__control/health`,
			reuseExistingServer: false,
			stdout: "pipe",
			stderr: "pipe",
		},
		{
			command: "node mock/receiver/app.ts",
			url: `${RECEIVER_MOCK_CONTROL_URL}/__control/health`,
			reuseExistingServer: false,
			stdout: "pipe",
			stderr: "pipe",
		},
		{
			command: "node mock/oidc/app.ts",
			url: `${OIDC_MOCK_CONTROL_URL}/__control/health`,
			reuseExistingServer: false,
			stdout: "pipe",
			stderr: "pipe",
		},
	],
});

import { spawnSync } from "node:child_process";
import {
	existsSync,
	mkdirSync,
	mkdtempSync,
	readFileSync,
	rmSync,
	symlinkSync,
	writeFileSync,
} from "node:fs";
import { homedir, tmpdir } from "node:os";
import { join } from "node:path";
import { expect, type Page } from "@playwright/test";
import {
	ADMIN_EMAIL,
	ADMIN_NAME,
	UPDATE_AGENT_IMAGE,
	UPDATE_COMPOSE_PROJECT,
	UPDATE_HUB_CONTAINER,
	UPDATE_HUB_IMAGE,
	UPDATE_HUB_VERSION,
	UPDATE_NETWORK,
	UPDATE_OLD_AGENT_VERSION,
	UPDATE_PORT,
	UPDATE_REGISTRY_CONTAINER,
	UPDATE_REGISTRY_HOST,
	UPDATE_REGISTRY_PORT,
	UPDATE_URL,
} from "../const.ts";
import { docker } from "./docker.ts";
import { installAuthenticator } from "./passkeys.ts";
import { readSetupCode } from "./setup-code.ts";

const e2eDir = join(import.meta.dirname, "../..");
const projectDir = join(e2eDir, "data", "agent-update");
const composeFile = join(projectDir, "compose.yaml");
const envFile = join(projectDir, ".env");
const clientConfigDir = join(projectDir, "docker-config");

const NETWORK_SUBNET = "10.231.77.0/24";
export const AGENT_IP = "10.231.77.10";
export const AGENT_ALIAS = "agent-e2e";
export const AGENT_HOSTNAME = "e2e-agent";
export const AGENT_EXTRA_HOST = "e2e-host:10.231.77.99";
export const ANONYMOUS_VOLUME_PATH = "/scratch";

const REGISTRY_IMAGE = "registry:3";
const UPDATER_CONTAINER = "orcacd-agent-updater";
const BROKEN_TAG = "broken";
const VOLATILE_LABELS = [
	"org.opencontainers.image.version",
	"com.docker.compose.image",
	"com.docker.compose.replace",
	"com.docker.compose.config-hash",
	"com.docker.compose.version",
];

export const REGISTRY_REPOSITORY = `${UPDATE_REGISTRY_HOST}/orca-agent`;
export const HUB_WS_URL = "ws://hub-update:8080/api/v1/ws";

export const agentUpdateSupported = process.platform === "linux";

function run(args: string[], input?: string, env?: NodeJS.ProcessEnv) {
	const result = spawnSync("docker", args, {
		encoding: "utf8",
		input,
		env: env ? { ...process.env, ...env } : process.env,
		maxBuffer: 64 * 1024 * 1024,
		timeout: 15 * 60_000,
	});
	if (result.status !== 0) {
		throw new Error(`docker ${args.join(" ")} failed: ${result.stderr}`);
	}
	return result.stdout.trim();
}

export function imageRef(tag: string) {
	return `${REGISTRY_REPOSITORY}:${tag}`;
}

export function ensureImages() {
	const images = [
		UPDATE_HUB_IMAGE,
		`${UPDATE_AGENT_IMAGE}:${UPDATE_OLD_AGENT_VERSION}`,
		`${UPDATE_AGENT_IMAGE}:${UPDATE_HUB_VERSION}`,
	];
	if (images.every((image) => docker(["image", "inspect", image]).ok)) {
		return;
	}
	run([
		"compose",
		"-f",
		join(e2eDir, "docker-compose.e2e.yml"),
		"--profile",
		"update",
		"build",
		"hub-update",
		"agent-update-old",
		"agent-update-new",
	]);
}

export async function startRegistry() {
	docker(["rm", "-f", UPDATE_REGISTRY_CONTAINER]);
	run([
		"run",
		"-d",
		"--name",
		UPDATE_REGISTRY_CONTAINER,
		"-p",
		`127.0.0.1:${UPDATE_REGISTRY_PORT}:5000`,
		REGISTRY_IMAGE,
	]);
	await expect
		.poll(async () => (await fetch(`http://${UPDATE_REGISTRY_HOST}/v2/`).catch(() => null))?.ok, {
			timeout: 60_000,
		})
		.toBe(true);
}

function pushTo(source: string, tag: string) {
	const target = imageRef(tag);
	run(["tag", source, target]);
	run(["push", target]);
	docker(["image", "rm", target]);
}

export function pushAgent(version: string, tag = version) {
	pushTo(`${UPDATE_AGENT_IMAGE}:${version}`, tag);
}

export function pushBrokenAgent(tag = UPDATE_HUB_VERSION) {
	const source = `${UPDATE_AGENT_IMAGE}:${BROKEN_TAG}`;
	run(
		["build", "-t", source, "-"],
		`FROM ${UPDATE_AGENT_IMAGE}:${UPDATE_HUB_VERSION}\nCMD ["unknown-command"]\n`,
	);
	pushTo(source, tag);
}

export async function startHub() {
	docker(["rm", "-f", UPDATE_HUB_CONTAINER]);
	docker(["network", "create", "--subnet", NETWORK_SUBNET, UPDATE_NETWORK]);
	run([
		"run",
		"-d",
		"--name",
		UPDATE_HUB_CONTAINER,
		"--network",
		UPDATE_NETWORK,
		"--network-alias",
		"hub-update",
		"-p",
		`127.0.0.1:${UPDATE_PORT}:8080`,
		"-e",
		`APP_URL=${UPDATE_URL}`,
		"-e",
		"APP_SECRET=supersecretkey_minimum_32_characters",
		UPDATE_HUB_IMAGE,
	]);
	await expect
		.poll(async () => (await fetch(`${UPDATE_URL}/api/v1/health`).catch(() => null))?.ok, {
			timeout: 60_000,
		})
		.toBe(true);
}

export async function registerAdmin(page: Page) {
	const setupCode = await readSetupCode(UPDATE_HUB_CONTAINER);
	await installAuthenticator(page);
	await page.goto(`/register#setup-code=${setupCode}`);
	await page.getByRole("textbox", { name: "name" }).fill(ADMIN_NAME);
	await page.getByRole("textbox", { name: "email" }).fill(ADMIN_EMAIL);
	await page.locator("form button[type='submit']").click();
	await page.waitForURL("/");
}

export function writeProject({ authToken, tag }: { authToken: string; tag: string }) {
	mkdirSync(projectDir, { recursive: true });
	writeFileSync(envFile, `AGENT_AUTH_TOKEN=${authToken}\n`);
	writeClientConfig();
	writeFileSync(
		composeFile,
		`name: ${UPDATE_COMPOSE_PROJECT}
services:
  agent:
    image: ${imageRef(tag)}
    use_api_socket: true
    restart: unless-stopped
    user: "0:0"
    hostname: ${AGENT_HOSTNAME}
    stop_grace_period: 7s
    extra_hosts:
      - ${AGENT_EXTRA_HOST}
    labels:
      e2e.marker: kept
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    environment:
      HUB_URL: ${HUB_WS_URL}
      AUTH_TOKEN: \${AGENT_AUTH_TOKEN}
      E2E_MARKER: kept
    volumes:
      - deployments:/deployments
      - ${ANONYMOUS_VOLUME_PATH}
    networks:
      hub:
        ipv4_address: ${AGENT_IP}
        aliases:
          - ${AGENT_ALIAS}
volumes:
  deployments:
networks:
  hub:
    external: true
    name: ${UPDATE_NETWORK}
`,
	);
}

function writeClientConfig() {
	mkdirSync(clientConfigDir, { recursive: true });
	const credentials = Buffer.from("e2e:password").toString("base64");
	writeFileSync(
		join(clientConfigDir, "config.json"),
		JSON.stringify({ auths: { [UPDATE_REGISTRY_HOST]: { auth: credentials } } }),
	);
	const userPlugins = join(homedir(), ".docker", "cli-plugins");
	const plugins = join(clientConfigDir, "cli-plugins");
	if (existsSync(userPlugins) && !existsSync(plugins)) {
		symlinkSync(userPlugins, plugins);
	}
}

function compose(args: string[]) {
	return run(
		[
			"compose",
			"-f",
			composeFile,
			"--project-directory",
			projectDir,
			"--env-file",
			envFile,
			...args,
		],
		undefined,
		{ DOCKER_CONFIG: clientConfigDir },
	);
}

export function startAgent() {
	compose(["rm", "-sf", "agent"]);
	docker(["rm", "-f", UPDATER_CONTAINER]);
	// A host that has the image already would not pull it, and a pull is what makes it updatable
	docker(["image", "rm", "-f", ...pulledImages()]);
	compose(["pull", "agent"]);
	compose(["up", "-d", "--force-recreate", "agent"]);
}

export function composeUp() {
	compose(["up", "-d", "agent"]);
}

function pulledImages() {
	return ["latest", UPDATE_OLD_AGENT_VERSION, UPDATE_HUB_VERSION].map(imageRef);
}

export function removeProject() {
	spawnSync(
		"docker",
		[
			"compose",
			"-p",
			UPDATE_COMPOSE_PROJECT,
			"down",
			"--volumes",
			"--remove-orphans",
			"--timeout",
			"1",
		],
		{ encoding: "utf8" },
	);
}

export function agentContainerId() {
	return run([
		"ps",
		"-aq",
		"--filter",
		`label=com.docker.compose.project=${UPDATE_COMPOSE_PROJECT}`,
		"--filter",
		"label=com.docker.compose.service=agent",
	]);
}

export function printDiagnostics(title: string) {
	const sections = [
		["hub", UPDATE_HUB_CONTAINER],
		["agent", agentContainerId()],
		["updater", UPDATER_CONTAINER],
		["registry", UPDATE_REGISTRY_CONTAINER],
	].map(([name, container]) => {
		const logs = container ? docker(["logs", "--tail", "150", container]) : undefined;
		const output = logs ? `${logs.stdout}\n${logs.stderr}`.trim() : "no container";
		return `--- ${name} (${container || "-"}) ---\n${output}`;
	});
	console.log(`::group::Diagnostics after "${title}"\n${sections.join("\n")}\n::endgroup::`);
}

export function printComposeDrift(containerId: string) {
	const env = { ...process.env, DOCKER_CONFIG: clientConfigDir };
	const base = ["compose", "-f", composeFile, "--project-directory", projectDir, "--env-file", envFile];
	const capture = (args: string[]) => {
		const result = spawnSync("docker", [...base, ...args], { encoding: "utf8", env });
		return `$ docker compose ${args.join(" ")}\n${result.stdout}${result.stderr}`.trim();
	};
	const hash = docker([
		"inspect",
		"-f",
		'{{index .Config.Labels "com.docker.compose.config-hash"}}',
		containerId,
	]).stdout;
	const report = [
		`container hash: ${hash}`,
		capture(["version"]),
		capture(["config", "--hash", "agent"]),
		capture(["--verbose", "up", "-d", "--dry-run", "agent"]),
	];
	console.log(`::group::Compose drift\n${report.join("\n")}\n::endgroup::`);
}

export function updaterExists() {
	return docker(["inspect", UPDATER_CONTAINER]).ok;
}

export function agentConfig(id: string) {
	const [info] = JSON.parse(run(["inspect", id])) as Record<string, any>[];
	const labels = Object.fromEntries(
		Object.entries(info.Config.Labels as Record<string, string>).filter(
			([key]) => !VOLATILE_LABELS.includes(key),
		),
	);
	const networks = Object.fromEntries(
		Object.entries(info.NetworkSettings.Networks as Record<string, any>).map(([name, network]) => [
			name,
			{
				aliases: ((network.Aliases ?? []) as string[])
					.filter((alias) => !info.Id.startsWith(alias))
					.sort(),
				ipam: network.IPAMConfig ?? null,
			},
		]),
	);
	const dockerConfigDir = (info.Config.Env as string[])
		.find((entry) => entry.startsWith("DOCKER_CONFIG="))
		?.slice("DOCKER_CONFIG=".length);

	return {
		name: info.Name as string,
		path: info.Path as string,
		args: info.Args as string[],
		config: { ...info.Config, Env: (info.Config.Env as string[]).toSorted(), Labels: labels },
		// The volume of an anonymous mount is compared through mounts
		hostConfig: {
			...info.HostConfig,
			Binds: ((info.HostConfig.Binds ?? []) as string[]).toSorted((a, b) => a.localeCompare(b)),
			Mounts: (info.HostConfig.Mounts ?? []).map((mount: Record<string, unknown>) => ({
				Target: mount.Target,
				Type: mount.Type,
			})),
		},
		mounts: [...info.Mounts].sort((a, b) => a.Destination.localeCompare(b.Destination)),
		networks,
		dockerConfig: dockerConfigDir ? readContainerFile(id, `${dockerConfigDir}/config.json`) : null,
	} as Record<string, any>;
}

function readContainerFile(id: string, path: string) {
	const dir = mkdtempSync(join(tmpdir(), "orca-agent-update-"));
	try {
		const target = join(dir, "file");
		return docker(["cp", `${id}:${path}`, target]).ok ? readFileSync(target, "utf8") : null;
	} finally {
		rmSync(dir, { recursive: true, force: true });
	}
}

export function agentImageId(id: string) {
	return run(["inspect", "-f", "{{.Image}}", id]);
}

export function cleanup() {
	removeProject();
	docker(["rm", "-f", UPDATER_CONTAINER, UPDATE_HUB_CONTAINER, UPDATE_REGISTRY_CONTAINER]);
	docker(["network", "rm", UPDATE_NETWORK]);
	docker(["image", "rm", "-f", ...pulledImages(), `${UPDATE_AGENT_IMAGE}:${BROKEN_TAG}`]);
	rmSync(projectDir, { recursive: true, force: true });
}

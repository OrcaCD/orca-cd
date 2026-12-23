export const APP_URL = "http://localhost:8090";

export const ADMIN_NAME = "Testadmin";
export const ADMIN_EMAIL = "testadmin@example.com";

// IDs of the built-in roles created by the hub's migrations
export const ADMIN_ROLE_ID = "00000000-0000-7000-8000-000000000001";
export const USER_ROLE_ID = "00000000-0000-7000-8000-000000000002";

export const DEMO_URL = "http://localhost:8091";
export const DEMO_EMAIL = "demo@orcacd.dev";
export const DEMO_COMPOSE_PROJECT = "orca-e2e-demo";

export const CLI_PORT = 8092;
export const CLI_URL = `http://localhost:${CLI_PORT}`;
export const CLI_HUB_CONTAINER = "orca-hub-e2e-cli";
export const CLI_DATA_VOLUME = "orca-hub-e2e-cli-data";

export const HUB_IMAGE = "orca-hub-e2e-test";
export const HUB_CONTAINER = "orca-hub-e2e-test";
export const AGENT_CONTAINER = "orca-agent-e2e-test";
export const AGENT_IMAGE = "orca-agent-e2e-test";
export const DUPLICATE_AGENT_CONTAINER = "orca-agent-e2e-duplicate";
export const HUB_WS_URL = "ws://hub:8080/api/v1/ws";

export const GITEA_MOCK_API_PORT = 3443;
export const GITEA_MOCK_CONTROL_PORT = 3444;
export const GITEA_MOCK_CONTROL_URL = `http://127.0.0.1:${GITEA_MOCK_CONTROL_PORT}`;

export const RECEIVER_MOCK_API_PORT = 3445;
export const RECEIVER_MOCK_CONTROL_PORT = 3446;
export const RECEIVER_MOCK_CONTROL_URL = `http://127.0.0.1:${RECEIVER_MOCK_CONTROL_PORT}`;

export const REGISTRY_CONTAINER = "orca-registry-e2e";
export const REGISTRY_PORT = 5055;
export const REGISTRY_HOST = `127.0.0.1:${REGISTRY_PORT}`;

export const OIDC_MOCK_API_PORT = 3447;
export const OIDC_MOCK_CONTROL_PORT = 3448;
export const OIDC_MOCK_CONTROL_URL = `http://127.0.0.1:${OIDC_MOCK_CONTROL_PORT}`;
export const OIDC_MOCK_ISSUER = `http://host.docker.internal:${OIDC_MOCK_API_PORT}`;

export const UPDATE_HUB_VERSION = "0.9.0";
export const UPDATE_OLD_AGENT_VERSION = "0.8.0";
export const UPDATE_MAIN_HUB_IMAGE = "orca-hub-e2e-update-main";
export const UPDATE_MAIN_HUB_VERSION = "main-200";
export const UPDATE_MAIN_OLD_AGENT_VERSION = "main-100";
export const UPDATE_MAIN_NEWER_VERSION = "main-300";
export const UPDATE_PORT = 8093;
export const UPDATE_URL = `http://localhost:${UPDATE_PORT}`;
export const UPDATE_HUB_IMAGE = "orca-hub-e2e-update";
export const UPDATE_HUB_CONTAINER = "orca-hub-e2e-update";
export const UPDATE_AGENT_IMAGE = "orca-agent-e2e-update";
export const UPDATE_NETWORK = "orca-e2e-update";
export const UPDATE_COMPOSE_PROJECT = "orca-e2e-update-agent";
export const UPDATE_REGISTRY_CONTAINER = "orca-registry-e2e-update";
export const UPDATE_REGISTRY_PORT = 5056;
export const UPDATE_REGISTRY_HOST = `127.0.0.1:${UPDATE_REGISTRY_PORT}`;

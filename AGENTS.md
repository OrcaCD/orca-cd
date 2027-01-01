# AGENTS.md

OrcaCD is **GitOps for Docker Compose**: a self-hosted alternative for people who would never run Kubernetes, so it is not trying to be ArgoCD or Flux. Weigh every design choice by developer experience and simple installation, without giving up a secure, robust architecture.

Two Go binaries:

- **Hub**: the control plane. It runs the Gin REST API and SQLite, and in production it embeds the React SPA (`hub.Dockerfile` builds Node, then Go).
- **Agent**: runs on each Docker host and executes deployments for the hub.

```
Frontend (React SPA)
    │  HTTP /api/v1/*  +  SSE for live updates
    ▼
Hub (Go, :8080)  ◄── WebSocket (encrypted protobuf) ──►  Agent (Go, on each Docker host)
```

## Commands

Run backend commands from `backend/` (`just --list` shows the recipes) and frontend or e2e commands from `frontend/` or `e2e/` (see their `package.json` scripts, invoked as `node --run <script>`). Things the recipes don't tell you:

- The Justfile loads `backend/.env`. Create it from `backend/.env.dev.example`.
- Go tests need CGO, because of SQLite and the race detector. Copy the tags from `just test` when you narrow a run:
  ```sh
  CGO_ENABLED=1 go test -tags=nomsgpack -race -run TestName ./internal/hub/routes/
  ```
- After editing any `.proto` file in `backend/internal/proto/`, run `just proto` from `backend/` to regenerate the Go bindings.
- Frontend lint is type-aware oxlint, and warnings fail it. Formatting is oxfmt (`node --run format`), not Prettier.
- After editing `frontend/messages/`, run `node --run translations:check`.
- E2E (`e2e/`, Playwright): `pnpm test` builds the hub from `e2e/docker-compose.e2e.yml` on :8090. Git providers are mocked by `e2e/mock/gitea/` and notification targets by `e2e/mock/receiver/`. The agent and application tests start the agent container themselves, so they need the Docker socket.
- Full dev stack: `just dev-all` runs hub, agent, frontend and the Gitea mock, and Vite proxies `/api` to the hub on :8080. `docker compose -f docker-compose.dev.yml up --build` runs the same stack in containers.

## Codebase map

- `backend/internal/hub/handlers.go`: `RegisterRoutes` defines every `/api/v1` route. Handlers live in `routes/`.
- `backend/internal/hub/{repositories,applications}/`: Git sync, polling, image-pull webhooks and the deploy queue. `deployer/` turns application state into agent commands, and `websocket/` is the hub side of the agent connection.
- `backend/internal/hub/{sse,applicationevents}/`: live updates pushed to the frontend.
- `backend/internal/hub/crypto/`: AEGIS-256 encryption for sensitive DB fields.
- `backend/internal/agent/docker/`: Compose deploys, image polling, health watching and the mount/security policy.
- In `backend/internal/proto/`, `orcacd_messages.proto` defines the Hub↔Agent envelopes (`ClientMessage` and `ServerMessage`). The other `.proto` files group payloads by domain. `internal/shared/wscrypto/` handles the hybrid ML-KEM-768 + X25519 handshake that keys the socket.
- `frontend/src/routes/`: TanStack Router file routes. Authenticated pages sit under `_authenticated/`. `frontend/src/lib/` holds one API client per domain. `frontend/src/components/` is grouped by the same domains, with the parts the list and detail pages share in `resources/`.
- Generated, so regenerate instead of editing: `backend/internal/proto/*.pb.go`, `frontend/src/routeTree.gen.ts`, `frontend/src/lib/paraglide/`.
- Version info is injected through ldflags into `internal/version/version.go`.

## Conventions

- **Comments**: write one only for what the code cannot say, such as the _why_, an invariant, a gotcha or a security reason. Make names and structure carry the _what_. A trailing comment that gives a value's unit (`// 6 minutes`) is welcome. Don't add comments that narrate steps, restate the code, label sections or describe the change being made.
- **Database**: use the GORM Generics API (`gorm.G[T](db)`). Every schema change gets a new numbered up/down pair in `backend/internal/hub/db/migrations/`. Leave existing migrations untouched.
- **UI**: build from the shadcn/ui (base-nova) and Base UI components in `frontend/src/components/ui/`. Treat that folder as vendored: wrap or compose the components elsewhere, and never edit them.
- **i18n**: Paraglide messages live in `frontend/messages/{en,de}.json`. Add every new key to all locales.
- **Forms**: use TanStack Form with Zod.
- **Tests**: every feature or bug fix ships with tests that would fail without it.
- **PRs**: PRs are squash-merged, and titles follow Conventional Commits with a scope, e.g. `feat(hub): …` or `fix(ui): …`.

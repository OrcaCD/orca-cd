# Contributing

Any contribution is greatly appreciated. You don't need to be a developer to contribute. You can help by translating the app, reporting issues, or simply sharing your ideas for new features.

If you have any questions, please do not hesitate to contact us.

Read our [Code of Conduct](CODE_OF_CONDUCT.md) to keep our community approachable and respectable.

## Security

If you would like to report a security vulnerability, please take a look at [SECURITY.md](SECURITY.md)

## Translations

_Instructions will be added later._

## Code contributions

We welcome code contributions and encourage clear, well-documented changes that include appropriate tests.
When introducing a new feature, please ensure you add relevant tests.
For breaking changes or major new features, open an issue beforehand to discuss your proposal with the team.

### Required tools

**Backend:**

| Tool                                                             | Version | Purpose                     |
| ---------------------------------------------------------------- | ------- | --------------------------- |
| [Go](https://go.dev/dl/)                                         | 1.27+   | Language runtime            |
| [golangci-lint](https://golangci-lint.run/welcome/install/)      | v2.14+  | Linting                     |
| [just](https://just.systems/man/en/packages.html)                | latest  | Task runner                 |
| [buf](https://buf.build/docs/cli/installation/)                  | latest  | Protobuf tooling            |
| [protoc-gen-go](https://protobuf.dev/reference/go/go-generated/) | latest  | Go protobuf code generation |
| [gotestsum](https://github.com/gotestyourself/gotestsum#install) | latest  | Cleaner go test summary     |

**Frontend:**

| Tool                           | Version       | Purpose         |
| ------------------------------ | ------------- | --------------- |
| [Node.js](https://nodejs.org/) | 26.x          | Runtime         |
| [pnpm](https://pnpm.io/)       | 12.x or newer | Package manager |

### Setting up the development environment

1. Install all required tools listed above.
2. Clone the repository and navigate to the project directory.
3. For the frontend, navigate to the `frontend/` directory and run `pnpm i --frozen-lockfile` to install dependencies.
4. Copy the `.env.dev.example` file in the `backend/` directory to `.env` and adjust any necessary environment variables.
5. Run the frontend development server with `node --run dev` from the `frontend/` directory.
6. Run the backend services with `just run-hub` and `just run-agent` in the `backend/` directory. If [air](https://github.com/air-verse/air) is installed, they rebuild and restart on code changes, otherwise they fall back to a plain `go run`.
7. Access the app at `http://localhost:3000` and the hub API at `http://localhost:8080` by default. To change the hub port, set `PORT` in `backend/.env` and restart the hub and frontend dev server. A `PORT` value exported in the shell that starts Vite takes precedence.

### Running locally with Docker

A Docker Compose file is provided for running the full stack locally:

```sh
docker compose -f docker-compose.dev.yaml up --build
```

The hub service will be available at `http://localhost:8080`.

### Testing with the Gitea mock

To test repositories and deployments without a real Git provider, run the Gitea mock from `e2e/mock/gitea/`. It serves the repositories in a local directory laid out as `<owner>/<repo>/<branch>/<files>`, and every change you save there becomes a new commit. An empty directory is seeded with a demo repository (`orca/demo`).

- **Native:** `just dev` and `just dev-all` start it (or run `just run-gitea-mock` on its own). It serves `backend/data/gitea-mock` at `https://localhost:3440`. Your `backend/.env` needs the `ALLOWED_INTERNAL_IPS` and `CA_CERT_FILE` values from `.env.dev.example`.
- **Docker:** `docker compose -f docker-compose.dev.yml --profile gitea-mock up --build`. It serves `data/gitea-mock` at `https://gitea-mock:3440`.

Add a repository with the Gitea provider and a URL like `https://localhost:3440/orca/demo`.

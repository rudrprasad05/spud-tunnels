# Spudshell

Spudshell is an open-source, self-hosted management plane for one owner's
small fleet (up to 10 Linux and macOS devices). It shows every device's metrics,
logs, Docker status, services, OS updates and health in one private,
phone-friendly UI that you can open on any of your devices. It emails you when
something needs attention, and it keeps itself updated with signed,
automatically rolled-back releases.

**Phase 1** (current target) runs over your existing Tailscale tailnet.
Spudshell's own encrypted peer-to-peer network is deferred to Phase 2.

> **Status:** the requirements and docs are at SRS v0.2. The code in this
> repository still implements the v0.1 prototype (WireGuard data plane,
> coordination service and a PostgreSQL-backed management API). The developer
> commands below describe that prototype. See
> [docs/architecture.md §9](docs/architecture.md#9-current-codebase-vs-phase-1)
> for what Phase 1 reuses, reworks or retires.

## Documentation

| Document | Purpose |
| --- | --- |
| [docs/SRS.md](docs/SRS.md) | Requirements (v0.2), the source of truth |
| [docs/architecture.md](docs/architecture.md) | Phase 1 design and current-code mapping |
| [docs/ui-design.md](docs/ui-design.md) | UI design system (derived from Kana) and frontend stack |
| [docs/management-runbook.md](docs/management-runbook.md) | Operator workflow: install, pair, use, alerts, updates |
| [docs/networking-runbook.md](docs/networking-runbook.md) | Tailscale prerequisites and checks |
| [docs/release-process.md](docs/release-process.md) | Offline-signed release procedure |
| [docs/security-model.md](docs/security-model.md) | What is protected and what is trusted |
| [docs/development.md](docs/development.md) | Developer notes |
| [docs/prompts/device-management-live.md](docs/prompts/device-management-live.md) | Brief for live device management on the Phase 1 agent, plus device insights (run first) |
| [docs/prompts/complete-phase1-management.md](docs/prompts/complete-phase1-management.md) | Brief for completing Phase 1: a fully working management plane |
| [docs/prompts/build-management-phase1.md](docs/prompts/build-management-phase1.md) | Earlier Phase 1 brief (superseded) |
| [docs/prompts/rebuild-management-ui.md](docs/prompts/rebuild-management-ui.md) | Brief for rebuilding the UI on the Kana-derived design system |
| [docs/archive/v0.1/](docs/archive/v0.1/ARCHIVE.md) | Previous (v0.1) documentation |

## First run (v0.1 prototype)

```bash
make setup
make db-up
make migrate-up
make db-check
make dev
```

`make setup` creates `.env` from `.env.example` only when `.env` is absent. It never overwrites that file. `DATABASE_URL` is the API connection string; Compose uses `POSTGRES_*` to initialize its database, so those values must match for local development. Changing initializer credentials does not change an existing named-volume database.

To run without PostgreSQL:

```bash
make setup
DATABASE_ENABLED=false make dev
```

The API remains explicit about this mode: readiness returns HTTP 200 with `database=disabled`. An enabled but unavailable database is a startup failure; it is never silently disabled.

## Layout

```text
cmd/api/          Go HTTP API
cmd/agent/        minimal signal-aware agent
cmd/spudshell/    version, doctor, and db-check CLI
internal/         config, database, HTTP API, and agent packages
migrations/       reversible Goose migrations
web/dashboard/    React 19 + Vite + TypeScript static dashboard (see docs/ui-design.md)
scripts/          safe dotenv loading and process helpers
compose.yaml      local PostgreSQL service
```

## Prerequisites

- Go 1.25.x
- Node.js 24.13.x and npm 11.x (`.nvmrc` is included)
- Python 3 for the safe shell dotenv helper
- Docker Compose for PostgreSQL-backed development

The Go module path is `github.com/spud/spudshell`, chosen because this repository has no remote module metadata yet.

## Configuration

The Go programs locate the root by walking upward until `go.mod` is found, then read `<root>/.env`. Set `SPUDSHELL_ENV_FILE` to use another file. Process environment variables always override dotenv values. The dotenv file is parsed as data; it is never sourced as shell code. Make commands use the same precedence rules through `scripts/load-env.sh`.

See [.env.example](.env.example) for every supported setting. The local PostgreSQL values in that file are development-only placeholders, not credentials for production. `DATABASE_URL` may point to the Compose database or any external PostgreSQL instance.

## Commands

```text
make help             list commands
make setup            create .env, install npm deps, install pinned Goose
make doctor           show safe config and bounded API reachability
make dev              run API and dashboard together with cleanup
make dev-api          run the API
make dev-web          run the dashboard
make dev-agent        run the agent
make db-up            start PostgreSQL and wait up to 60 seconds for health
make db-down          stop PostgreSQL without deleting its volume
make db-logs          follow PostgreSQL logs
make db-check         execute a real SELECT 1 through the Go CLI
make migrate-up       apply migrations
make migrate-down     roll back one migration
make migrate-status   show migration status
make fmt              format Go and frontend files
make lint             run Go vet and frontend checks
make check            run static checks
make test             run focused Go tests
make build            build Go binaries and the static dashboard
make clean            remove generated binaries and frontend build output
```

`migrate-down` changes schema and rolls back exactly one migration. No migration runs automatically when the API starts.

## API and dashboard

- `GET /health/live` returns 200 without querying PostgreSQL.
- `GET /health/ready` pings PostgreSQL with a one-second bound when enabled and returns 503 when unavailable.
- `GET /api/v1/system/info` returns non-sensitive build and environment metadata.

The dashboard (React 19, Vite, Tailwind CSS 4) uses relative browser requests to `/api/v1/system/info`, `/api/v1/devices` and the per-device metrics, history, logs and reboot endpoints. Vite proxies them to `DASHBOARD_API_PROXY_TARGET` during development. That setting is tooling-only; database credentials are never exposed to browser code. The static build is emitted under `web/dashboard/build/` (`index.html` doubles as the SPA fallback) and does not contact the API during build. Fonts are bundled from npm packages; the UI makes no third-party requests. Development works without `SPUDSHELL_MANAGEMENT_TOKEN`, because the API accepts loopback requests when `APP_ENV=development`; the browser never stores tokens or secrets. Dashboard npm scripts: `dev`, `build`, `check` (type-check and lint), `format`.

Go binaries are emitted under `bin/`.

## Troubleshooting

If ports 8080, 5173, or 5432 are occupied, change the corresponding values in `.env` or the process environment. If Docker is unavailable, use `DATABASE_ENABLED=false` for the API/dashboard flow. If a database startup check fails, verify PostgreSQL health and that `DATABASE_URL` matches `POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD`, and `POSTGRES_PORT`.

## Networking commands (v0.1 prototype, Phase 2 reference)

```text
spudshell network init --name spud --device-name fedora --control https://control.example
spudshell invite create --expires 10m
spudshell join --device-name debian --control https://control.example
spudshell status
spudshell peers
spudshell device rename debian debian-lab
spudshell device revoke <device-id>
spudshell doctor
```

`cmd/control` is the separately runnable coordination service. Use a TLS
reverse proxy in front of it; it stores signed membership and single-use nonce
state, never device private keys or plaintext tunnel traffic. The release
installer is `scripts/install-release.sh`; `scripts/setup.sh` remains the
developer-only setup script.

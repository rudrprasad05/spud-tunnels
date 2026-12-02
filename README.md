# Spudshell

Spudshell is a small monorepo foundation for a Go API, local agent, Go CLI, and SvelteKit dashboard. This milestone establishes configuration, health checks, PostgreSQL connectivity, migrations, and local development. It intentionally does not implement authentication, enrollment, networking, remote commands, or production deployment.

## First run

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
web/dashboard/    SvelteKit + TypeScript static dashboard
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

The dashboard uses relative browser requests to `/api/v1/system/info` and `/health/ready`. Vite proxies them to `DASHBOARD_API_PROXY_TARGET` during development. That setting is tooling-only; database credentials are never exposed to browser code. The static build is emitted under `web/dashboard/build/` and does not contact the API during build.

Go binaries are emitted under `bin/`.

## Troubleshooting

If ports 8080, 5173, or 5432 are occupied, change the corresponding values in `.env` or the process environment. If Docker is unavailable, use `DATABASE_ENABLED=false` for the API/dashboard flow. If a database startup check fails, verify PostgreSQL health and that `DATABASE_URL` matches `POSTGRES_DB`, `POSTGRES_USER`, `POSTGRES_PASSWORD`, and `POSTGRES_PORT`.

## Next milestone

The next milestone is persistent device identity and authenticated enrollment.

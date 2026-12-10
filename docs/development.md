# Development notes

**Source of truth:** [SRS v0.2](SRS.md). Design: [architecture.md](architecture.md).
**Previous version:** [archive/v0.1/development.md](archive/v0.1/development.md)

## 1. Current state of the repository

Phase 1 is implemented: per-device agent, privileged helper, CLI and React dashboard (see [architecture.md §9](architecture.md#9-codebase-map-phase-1-implemented)). The v0.1 WireGuard, coordination and control-server code lives under `phase2/` and is frozen; PostgreSQL is removed.

| Command | Does |
| --- | --- |
| `make setup` | Install dashboard dependencies |
| `make dev` | Two real agents on loopback (state in `.dev/`, ports 7443 and 7444, paired automatically) plus the Vite dev server. Owner password and TOTP secret go to `.dev/init-a.txt` |
| `make lint` / `make test` | `go vet` + `tsc` + `eslint` / Go tests (no root or Docker needed) |
| `make build` | Builds the dashboard, embeds it, and builds `bin/spudshell-agent` (release tag), `bin/spudshell-helper`, `bin/spudshell` |
| `make test-integration` | Root, systemd, Docker and SMART tests; **not implemented yet** |

Dev tips: run the helper as a normal user with `-uid $(id -u) -dry-run` so reboot and restart are logged, never performed. Never reboot or restart units on a development machine.

## 2. Phase 1 development workflow (target)

These are the development rules for Phase 1. Tooling for them is part of the Phase 1 work.

- **Prerequisites:** Go 1.25.x, Node.js 24.13.x and npm 11.x (`.nvmrc`). Phase 1 needs no PostgreSQL and no Docker Compose. Docker is needed only to test the Docker collector.
- **Single binary:**
  - The dashboard (`web/dashboard`, rebuilt as React 19 + Vite following [ui-design.md](ui-design.md)) is built statically and embedded into the agent with `go:embed`.
  - Fonts (Fraunces, Inter, JetBrains Mono) are bundled as files. No Google Fonts or CDN requests (UI-012).
  - During UI work, Vite serves the dashboard and proxies `/api` to a running agent, as it does today with `DASHBOARD_API_PROXY_TARGET`.
  - No secrets are exposed to the browser bundle.
- **UI workflow (`web/dashboard`):**
  - `make dev` runs the API and Vite together. `make dev-web` runs Vite alone, and proxies `/api` and `/health` to `DASHBOARD_API_PROXY_TARGET` (default `http://127.0.0.1:8080`).
  - `npm run check` runs `tsc` (strict) and ESLint. ESLint rejects raw hex colours in `src/`: colours come only from the tokens in `src/styles/index.css`. `npm run format` runs Prettier. `npm run build` writes `build/`.
  - **No management token in development.** Leave `SPUDSHELL_MANAGEMENT_TOKEN` unset with `APP_ENV=development`: the API then accepts loopback requests, so the UI needs no credentials. The browser stores no tokens or secrets. It keeps only non-sensitive IDs and layouts in `localStorage` (last device, dashboard layouts, post-reboot maintenance marker).
  - **One API module.** Every request goes through `src/lib/api.ts` (typed, relative URLs, timeouts, same-origin credentials). Pages never call `fetch`.
  - **Fixtures.** Features without a backend yet (alerts, Docker, services and checks, OS status, updates, links, fleet settings, dashboard layout storage, sign-in) read typed JSON from `src/fixtures/` through functions in `api.ts`, and are wrapped in a `DummyBanner` or `DummyZone` ("Sample data — not connected yet"). Fixtures use invented names (`pi-home`, `nas`, `macbook`) and no real hostnames, addresses or keys. To connect a feature, replace the body of its `api.ts` function and delete the banner. Pages should not change.
  - **Sign-in is not enforced.** All authentication state lives in `src/lib/auth.ts`. Set `GATING_ENABLED` there once the session API exists.
  - **Seeing real charts.** History needs PostgreSQL (`make db-up`, `DATABASE_ENABLED=true`). Without it the history endpoint answers 503, and the Metrics page shows that instead of an empty chart.
- **Local multi-device fleet:** run several agents on one machine, each with its own state directory and port, to exercise pairing, proxying, replication and offline alerts:

  ```text
  SPUDSHELL_STATE_DIR=/tmp/spud-a SPUDSHELL_LISTEN=127.0.0.1:7443 SPUDSHELL_DEV_INSECURE_LISTEN=1 ./bin/spudshell-agent
  SPUDSHELL_STATE_DIR=/tmp/spud-b SPUDSHELL_LISTEN=127.0.0.1:7444 SPUDSHELL_DEV_INSECURE_LISTEN=1 ./bin/spudshell-agent
  ```

  The development flag allows binding outside the Tailscale interface with a self-signed certificate. It must be refused in release builds, and must log a warning whenever it is used.
- **Helper:** in development, the helper runs in **dry-run mode** and logs what it would do. It never reboots the development machine or swaps binaries outside the state directory.
- **Alerts:** a development notifier writes emails to a local file or stdout instead of calling Resend. Real Resend keys never go in `.env`, fixtures or tests.
- **Updates:** a local release fixture, signed with a **test key** that is never trusted by release builds, lets you test:
  - check, verify, stage, swap, health-gate and rollback;
  - refusal of tampered, unsigned, expired and downgraded releases.

## 3. Testing expectations

- **Unit tests stay unprivileged.** Tests that need root, systemd, launchd, Docker or real reboots are labelled, and run through one documented command or on a test device.
- **Required integration coverage** (maps to SRS §11):
  - pairing, including expiry and replay;
  - hub proxying, and rejection of unpaired keys;
  - fleet-state replication and conflict resolution;
  - credential change invalidating sessions;
  - a single offline-alert sender;
  - quota expiry;
  - the update rollback path;
  - Docker mutation being impossible through the helper.
- **Mobile layout:** automated viewport checks at 360 px wide for the core pages (UI-009).
- **Design conformance:** review new screens against [ui-design.md](ui-design.md): tokens only (no raw hex), the `Page`/`PageHeader`/`Panel` primitives, and the status mapping in §5.
- **Platform matrix before a stable release:** Linux amd64, Linux arm64 on a Raspberry Pi, and macOS (Apple Silicon and Intel).

## 4. Hygiene

- Never commit `.env`, keys, pairing codes, TOTP secrets, Resend keys, real tailnet names or device state.
- The release signing key never touches a development machine that is online during normal use (see [release-process.md](release-process.md)).

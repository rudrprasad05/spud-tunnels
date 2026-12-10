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

## First run

```bash
make setup
make dev          # two local agents + dashboard dev server; see docs/development.md
```

Production: install with `scripts/install-release.sh`, then on the first device `spudshell init` (password, authenticator QR, recovery codes), start `spudshell-agent`, and open `https://<device>.<tailnet>.ts.net:7443`. Add another device with `spudshell pair` on the first and `spudshell join <address>` on the new one. Nothing is collected about a device until you turn a source on in its Settings.

## Layout

| Path | Contents |
| --- | --- |
| `cmd/spudshell-agent` | Unprivileged agent: API, collectors, fleet, embedded dashboard |
| `cmd/spudshell-helper` | Privileged helper: typed local operations only |
| `cmd/spudshell` | CLI: init, pair, join, device, auth reset, actions, status, doctor |
| `internal/` | Agent packages (api, app, collectors, fleet, helper, store, …) |
| `web/dashboard` | React + Vite dashboard; `src/lib/api.ts` is the only backend module |
| `phase2/` | Frozen v0.1 WireGuard / coordination code (not built into releases) |
| `deploy/` | systemd units for the agent and helper |

## Requirements

Go 1.25+, Node 20+, and Tailscale on each device. Optional per feature: `smartctl` (disk health), Docker (container view), systemd.

## Commands

See [docs/development.md](docs/development.md) for `make dev`, `lint`, `test`, `build` and the helper dry-run workflow, and [docs/management-runbook.md](docs/management-runbook.md) for operating a fleet.

## Troubleshooting

`spudshell doctor` checks the state directory, credentials, Tailscale, the helper and `smartctl`, and says how to fix each failure. The agent refuses to listen on anything but Tailscale addresses; if Tailscale is down it waits and logs why.

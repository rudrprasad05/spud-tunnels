# Spudshell

Spudshell is an open-source, self-hosted management plane for one owner's
small fleet (up to 10 Linux and macOS devices). It shows every device's metrics,
logs, Docker status, services, OS updates and health in one private,
phone-friendly UI that you can open on any of your devices. It emails you when
something needs attention, and it keeps itself updated with signed,
automatically rolled-back releases.

**Phase 1** (current target) runs over your existing Tailscale tailnet.
Spudshell's own encrypted peer-to-peer network is deferred to Phase 2.

> **Status:** Phase 1 is implemented for Linux (amd64, arm64): the agent, the privileged
> helper, the dashboard, pairing, alerts with email, and signed self-updating releases.
> macOS support is in progress and not yet tested on a Mac: installer, launchd services,
> self-update and CPU, memory, storage and load metrics. Linux-only sources show as unsupported.
> Owner setup steps are in [docs/launch-checklist.md](docs/launch-checklist.md).

## Install

The same commands work on Linux and macOS. On macOS, install and connect Tailscale first
(`brew install tailscale` is the recommended variant).

```bash
curl -fsSL https://github.com/rudrprasad05/spud-tunnels/releases/latest/download/install.sh | sudo bash
sudo spudshell init                 # first device
sudo spudshell join <device>.ts.net # every other device
```

Releases are made by pushing a `vX.Y.Z` tag. Every installed device checks hourly and installs it on its own: the signature and checksum are verified, the new version is health-checked, and it rolls back automatically if it fails. See [docs/release-process.md](docs/release-process.md).

## Documentation

| Document | Purpose |
| --- | --- |
| [docs/SRS.md](docs/SRS.md) | Requirements (v0.2), the source of truth |
| [docs/architecture.md](docs/architecture.md) | Phase 1 design and current-code mapping |
| [docs/ui-design.md](docs/ui-design.md) | UI design system (derived from Kana) and frontend stack |
| [docs/management-runbook.md](docs/management-runbook.md) | Operator workflow: install, pair, use, alerts, updates |
| [docs/networking-runbook.md](docs/networking-runbook.md) | Tailscale prerequisites and checks |
| [docs/release-process.md](docs/release-process.md) | Tag-triggered signed releases and self-update |
| [docs/launch-checklist.md](docs/launch-checklist.md) | Owner steps to launch: GitHub secret, Tailscale, first release, install |
| [docs/security-model.md](docs/security-model.md) | What is protected and what is trusted |
| [docs/development.md](docs/development.md) | Developer notes |
| [docs/prompts/device-management-live.md](docs/prompts/device-management-live.md) | Brief for live device management on the Phase 1 agent, plus device insights (run first) |
| [docs/prompts/complete-phase1-management.md](docs/prompts/complete-phase1-management.md) | Brief for completing Phase 1: a fully working management plane |
| [docs/prompts/build-management-phase1.md](docs/prompts/build-management-phase1.md) | Earlier Phase 1 brief (superseded) |
| [docs/prompts/rebuild-management-ui.md](docs/prompts/rebuild-management-ui.md) | Brief for rebuilding the UI on the Kana-derived design system |
| [docs/archive/v0.1/](docs/archive/v0.1/ARCHIVE.md) | Previous (v0.1) documentation |

## Development

```bash
make setup
make dev          # two local agents + dashboard dev server; see docs/development.md
```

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

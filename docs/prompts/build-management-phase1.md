# Implementation prompt: build Spudshell Phase 1 (management over Tailscale)

> **Superseded** by [`complete-phase1-management.md`](complete-phase1-management.md), which fixes the remaining technical decisions and adds a full definition of done. This file is kept for reference.

You are working in the Spudshell repository. Implement Phase 1 as defined by `docs/SRS.md` (v0.2). Do not stop at a design, scaffold, mocked transport or list of suggestions. Inspect the repository first, preserve unrelated behaviour, then implement, test and document working vertical slices.

Read these before changing anything:
- `docs/SRS.md`, the source of truth;
- `docs/architecture.md`, the target design and the mapping from current code (§9);
- `docs/release-process.md`;
- `docs/security-model.md`;
- `docs/ui-design.md`, the UI design system (Kana-derived). The UI must follow it.

The networking-first prompt from v0.1 is archived at `docs/archive/v0.1/prompts/build-networking-mvp.md`. It is **not** in scope.

## Required outcome

The owner must be able to:

1. Install Spudshell with one command on Linux `amd64` and `arm64` (including a Raspberry Pi) and on macOS. The installer must verify the release signature before running anything.
2. `init` the first device (password, TOTP, recovery codes, optional Resend settings) and `join` further devices with single-use pairing codes.
3. Open `https://<device>.<tailnet>.ts.net:<port>` on any paired device, from a laptop or a phone, log in with password and TOTP, and switch between all paired devices from the left-nav selector without entering any other address or credential.
4. See, per opted-in device:
   - metrics and logs;
   - read-only Docker status;
   - watched systemd units;
   - HTTP/TCP health checks;
   - OS update and reboot-required status;
   - Tailscale path and uptime history;
   - service links;
   - diagnostics.

   See a fleet overview that lists problems first.
5. Build per-device dashboards from the built-in widget catalog, and export and import the fleet layout.
6. Receive Resend email alerts, including exactly one email when a device goes offline, "resolved" emails, quiet hours, mutes and a daily cap.
7. Have Spudshell update itself fleet-wide:
   - signed, canary first, in a maintenance window;
   - automatic rollback on a failed health check;
   - "check now" and "update all" from the UI.
8. Reboot a device from the UI after confirming by retyping its name.

## Non-negotiable constraints

- No central server, database or telemetry store. Device data stays on the device (SRS §3.3). Retire the PostgreSQL telemetry path rather than extending it.
- Hub-and-proxy access model with mTLS and pinned peer keys between agents. A Tailscale or other IP address is never identity.
- By default the agent listens only on Tailscale addresses. Use Tailscale HTTPS certificates where available.
- The agent runs unprivileged. The root helper exposes only the typed operations in architecture §6, and has no general exec or file write.
- The agent never gets direct access to the Docker socket. Docker access is read-only, through the helper filter.
- No remote shell, arbitrary command, container mutation or OS package installation.
- Updates are verified against the minisign-signed manifest using embedded public keys, with anti-rollback, manifest expiry and atomic swap. The release signing key never appears in CI.
- Secrets (keys, credentials, the Resend key, pairing codes) never appear in logs, URLs, alerts, exports or command-line arguments.
- Use established libraries for TLS, Argon2id, TOTP, Ed25519, minisign verification and SQLite. Pin versions.
- Leave the WireGuard and coordination code compiling, but out of Phase 1 release artifacts (Phase 2).

## Suggested order

1. **Agent core:** identity, SQLite store, listen-on-Tailscale, TLS (Tailscale cert with self-signed fallback), embedded UI, supervisor units.
2. **Auth:** `init`, password + TOTP + recovery codes, sessions, CSRF, rate limiting, `auth reset`.
3. **Pairing and fleet-shared state:** pairing codes, key pinning, replication, conflict handling, unpairing, heartbeats.
4. **Hub proxy and the fleet UI.** Rebuild `web/dashboard` as React + Vite per `docs/ui-design.md` §12: tokens, self-hosted fonts, shell, sidebar, device switcher, status language, mobile drawer and card layouts.
5. **Collectors,** each with its opt-in: metrics (reuse `internal/management/metrics.go`), logs, Docker through the helper, systemd, checks, OS status, Tailscale status, uptime.
6. **Retention and quota.**
7. **Alerts:** engine, Resend notifier, single offline sender, incidents, quiet hours, mutes, cap.
8. **Helper:** reboot, Docker filter, update install and rollback.
9. **Updates:** checker, verification, staging, health gate, canary rollout, UI and CLI.
10. **Widgets and dashboard editor;** layout export and import.
11. **Release pipeline and installer:** CI, reproducible builds, provenance, draft releases, signature-verifying installer, uninstall.

The owner needs a usable system early. Make sure steps 1–5 and 7 work end to end before polishing the later steps.

## Required verification

Automate everything that can safely be automated. Label tests that need privileges or real hardware, and run them through one documented command. Cover every SRS §11 acceptance criterion. In particular:
- pairing code expiry and replay rejection;
- rejection of unpaired keys;
- session invalidation after a credential change;
- the UI being unreachable on LAN addresses;
- exactly one offline email;
- quota oldest-first expiry;
- rollback of a broken update;
- refusal of tampered, unsigned, expired and downgraded releases;
- Docker mutation being impossible;
- 360 px viewport checks;
- no external font, script or style requests from the UI.

## Completion and handoff

Before declaring completion:
- Run formatting, static checks, unit and integration tests, cross-platform release builds and installer tests. Report the exact commands and results, including anything skipped and why.
- Update the README and the docs in `docs/` so they match the real behaviour. Remove the "target, not implemented" banners only where something is actually implemented.
- List changed files, design decisions, and remaining limitations honestly.
- Make sure `git diff --check` passes and that no secrets or machine state are committed.

# Implementation prompt: live device management on the Phase 1 agent

You are working in the Spudshell repository. The React UI in `web/dashboard` follows `docs/ui-design.md` and looks right, but much of the device-management area still shows sample data. Several screens that look live are also only partly real.

Your job:
1. Build the **Phase 1 agent backend** that the device-management area needs.
2. Add the **device insight features** in SRS §5.16.
3. Wire every device screen to real data, so that **no sample data remains anywhere in device management**.

All code written here must be the Phase 1 code that ships. **Do not extend the v0.1 control server, PostgreSQL or WireGuard paths.** Anything built on them would be thrown away.

Do not stop at a design, scaffold or partial slice. Do not declare completion while any item in §6 is unmet.

## 0. Read first

Read these before writing code:
- `docs/SRS.md` (v0.2 rev 1), especially §3, §5.2–5.11, §5.14–5.16, §7 and §11 items 20–22;
- `docs/architecture.md`;
- `docs/ui-design.md`;
- `docs/security-model.md`;
- `docs/development.md`;
- `docs/prompts/complete-phase1-management.md`. Its §1 "Decisions already made" applies here unchanged. This prompt covers that prompt's stages M0–M5 and M7 for the device scope, plus §5.16.

Then:
- **Baseline:** record `git status`, `make lint`, `make test` and `make build`.
- **Branch:** work on `phase1-management`, creating it if needed. Commit at the end of each milestone. Do not push or merge.

## 1. Future-proofing rules (no throwaway code)

Phase 2 will replace Tailscale with Spudshell's own tunnel. Code written now must survive that change unmodified, apart from adding a new transport.

1. **Transport is an interface.**
   - All agent-to-agent traffic goes through a `PeerTransport` interface (dial a peer by device ID, and report the path as direct, relayed, offline or unknown).
   - Phase 1 has one implementation, `tailscale`. Nothing outside the transport and Tailscale-status packages may know about Tailscale.
   - Peer records store **typed endpoints**: `{kind: "tailscale", address}`. Phase 2 adds `{kind: "spud", …}` without a schema change.
2. **Identity is permanent.**
   - Device identity (immutable UUID plus Ed25519 key) is created once and reused by Phase 2. Reuse or migrate the existing format in `internal/network/state.go`; never fork a second identity scheme.
   - One function resolves the state directory, and **every binary (CLI, agent, helper) uses it**, whether or not `.env` is loaded. (The v0.1 CLI and agent disagreed about this.)
3. **Fleet-shared records are signed and versioned now.**
   - Peers, settings and credentials are signed by the originating device key, with a Lamport version.
   - The record envelope has room for an owner signature, so Phase 2's owner-signed membership can be added without migrating data.
4. **Versioned contracts everywhere:**
   - `/api/v1` (browser) and `/peer/v1` (agents);
   - the helper protocol (`v1` handshake);
   - SQLite migrations;
   - fleet-record schema;
   - exported layouts and the diagnostics bundle format.
5. **Collectors are plugins.**
   - Each collector implements one interface: name, opt-in key, platform support, `Collect(ctx)`, and storage schema.
   - Each reports `supported`, `unsupported (reason)`, `disabled` or `error (reason)`. The UI renders those states from this report, never from assumptions.
   - Adding macOS or other platforms means adding an implementation, not editing callers.
6. **The API is device-addressed.**
   - Every device endpoint is `/api/v1/devices/{deviceId}/…`. The hub serves its own device locally, and proxies to peers over `/peer/v1` with the **same handler code**.
   - No endpoint may assume "the device running this process".
7. **The v0.1 code is frozen, not reworked.**
   - Move `cmd/control`, `internal/coordination`, the WireGuard parts of `internal/network` and the v0.1 agent sync loop behind a `phase2` build tag, or under `phase2/`. They must still compile; they are not used.
   - Remove PostgreSQL (`internal/database`, `migrations/`, `compose.yaml`, the DB make targets and env settings) from the build and the dev flow. Git history keeps them.
   - Reuse `internal/management/metrics.go` and `logs.go` by moving them into collectors.
8. **One API contract.** Generate the TypeScript API types from Go types, or add a test that fails when they drift. `web/dashboard/src/lib/api.ts` stays the only module that talks to the backend.

## 2. Backend to build

### 2.1 Agent core
- **`spudshell-agent`:**
  - state directory and SQLite in WAL mode, using a pure-Go driver with embedded migrations;
  - structured logging with secret redaction;
  - supervised by systemd or launchd.
- **Listener:** Tailscale addresses only, on port 7443. Dev mode adds `SPUDSHELL_DEV_INSECURE_LISTEN=1` for loopback with a self-signed certificate; it is refused in release builds.
  - TLS uses `tailscale cert` with automatic renewal, falling back to a self-signed certificate with a UI warning.
- **Embedded UI:** the dashboard build is embedded with `go:embed` and served with an SPA fallback. Vite dev proxying still works.

### 2.2 Authentication
Device data must not be served unauthenticated, so this ships now:
- `spudshell init`: password, TOTP and recovery codes.
- Sessions with CSRF protection, rate limiting, and `spudshell auth reset`.
- Turn on gating in `web/dashboard/src/lib/auth.ts`. Replace the sample sign-in with the real session API, and remove the sample QR code and the `DummyBanner` on the auth pages.

### 2.3 Fleet
- **Pairing:** `spudshell pair` and **Add device** in the UI, plus `spudshell join`, with the parameters in the complete-phase1 prompt §1.
- **Peer records:** rename, remove, and editable typed endpoints.
- **Heartbeats** every 30 seconds.
- **Hub proxy and fan-out:** per-peer timeouts, version-skew reporting, and the states *unreachable from this hub* and *stale*.
- **Device list:** `GET /api/v1/devices` is built from peer records plus heartbeats and replaces the v0.1 membership and control view. Fleet overview's device-derived content becomes real (online counts, exceptions derived from real metrics, failed units, checks and containers).

### 2.4 Privileged helper
`spudshell-helper` listens on a Unix socket and accepts only the `spudshell` user, checking peer credentials on every connection. Every request uses the typed protocol from `docs/architecture.md` §6:

| Operation | Notes |
| --- | --- |
| `system.reboot` | |
| `systemd.restart` | ACT-005. Reads a root-owned allowlist; refuses Spudshell and Tailscale units |
| `docker.query` | GET-only allowlist: list, inspect, stats, events, logs |
| `disk.health` | Runs `smartctl -j` and NVMe health queries |
| `read.*` | Enumerated privileged reads: auth log or journal for security events, and process or socket owners that the agent can't see |

- A `--dry-run` mode logs instead of acting.
- Reboot and restart are tested only in dry-run mode or in a disposable VM or container. **Never reboot or restart units on the development machine.**

### 2.5 Collectors and storage

Each collector has its own opt-in (MGT-003). All of them default to **off**, except that the installer or `init` may ask for confirmation to turn them on.

| Collector | Requirement | Notes |
| --- | --- | --- |
| System metrics | MET-001/002, INS-004 | Reuse `metrics.go`. Add load average and PSI. Raw samples plus downsampled rollups, so history works **without PostgreSQL** |
| Throughput | INS-005 | Network rates per interface; disk I/O rates per physical disk |
| Logs | LOG-001–007 | Journal (filtered by unit), configured app log files, Docker logs (through the helper), and agent, security and audit logs. **Severity, time range and pagination are filtered on the server**, not in the browser |
| Docker | DCK-001–005 | Through the helper. State, health, restarts, CPU, memory, ports, image |
| Services and checks | SVC-001–005 | Watch list, automatic failed-unit detection, timers, and HTTP/TCP/TLS-certificate checks. Check definitions are stored on the device and created, edited and deleted from the UI |
| OS status | OSS-002/003 | apt and dnf pending and security counts, reboot required, timezone and NTP. Package details are read-only |
| Tailscale status | OSS-001 | `tailscale status --json`: IP, MagicDNS name, per-peer path. Replaces the v0.1 "overlay address" everywhere |
| Uptime history | OSS-004 | Local boot records plus offline periods observed by peers |
| Processes | INS-001 | Top N by CPU and by memory. Command lines hidden by default; redacted when enabled |
| Disk health | INS-002 | Through the helper |
| Storage forecast | INS-003 | Computed from stored history |
| Listening ports | INS-006 | Includes HTTP(S) probing for link suggestions |
| Battery | INS-007 | Linux `/sys/class/power_supply`; macOS `pmset` and `ioreg` |
| Security events | INS-008 | Defaults to off |

Also build:
- **Retention and quota:** a 7-day default, a per-device quota, oldest-first expiry with audit records exempt, and the setup-time storage estimate.
- **Device-local stores**, each with an endpoint:
  - service links (UI-011), with port-based suggestions;
  - dashboard layout (WID-004), with export and import;
  - owner notes (INS-009);
  - opt-in settings and display name;
  - the restart allowlist (read-only over the API);
  - an audit log viewer.
- **Diagnostics:**
  - every value comes from the **selected** device, including its own build info, with the hub shown separately;
  - collector status;
  - storage usage;
  - the downloadable bundle (INS-011).
- **Comparison** (INS-010): one endpoint, or hub fan-out, returning aligned series for 2–4 devices.

### 2.6 Device alerts (local evaluation only)

The device dashboard's "Active alerts" widget and the alert conditions in §5.16 need real data, so build the **device-local** part of ALR now:
- rule evaluation for disk, CPU, memory, temperature, containers, units, checks, disk health, certificate expiry and reboot-required;
- incident state (firing or resolved) stored on the device;
- a per-device incidents endpoint.

Email delivery, offline detection by peers, quiet hours, mutes, the cap, and the fleet Alerts and Settings pages stay in `complete-phase1-management.md` M6. Keep the evaluator and the notifier separate, so that M6 only adds delivery.

### 2.7 Spudshell update status

The device Updates page must be real:
- the installed version;
- the latest release on the device's channel, from GitHub Releases;
- the last check time;
- a working **Check now**.

Installing updates (verify, stage, swap, health gate, rollback, rollout) is in M8 of the complete prompt. Until then, show the **Install** action as unavailable, with a plain explanation. It must not be sample data and must not fake success.

Move OS package updates off this page and onto OS status, as the SRS requires.

## 3. Frontend changes

Every change follows `docs/ui-design.md`: tokens, primitives, the §5 status mapping, mobile rules and the interaction rules.

| Screen | Change |
| --- | --- |
| `src/lib/api.ts` | Replace every fixture function used by device scope with a real endpoint. Delete `saveSetting`'s fake delay; settings, links, checks, notes and layout use real mutations with optimistic updates and rollback |
| `src/lib/queries.ts` | Delete `useFixture` once nothing in device scope uses it. Real queries poll every 15 s, or as appropriate for the data |
| `src/lib/layout-store.ts` | Load and save through the device layout API. `localStorage` may only cache, labelled with its age. Default layout comes from the agent |
| `src/lib/maintenance.ts` | Read maintenance and reboot state from the device or heartbeat, not `localStorage` |
| Dashboard (`device-dashboard.tsx`, `widgets.tsx`) | All widgets real. Remove the "saved in this browser only" banner. Add widgets for processes, disk health, forecast, throughput, ports, battery, failed units and timers, security events and notes (WID-002) |
| Metrics | History from the agent (no PostgreSQL). Add load and PSI, throughput charts, and the storage forecast. Unsupported sensors are labelled |
| Logs | All sources, per-unit and per-container filters, and server-side severity, time and pagination. Remove the "applied in the browser" note |
| Docker, Services & checks, OS status, Links, Settings | Real data and real saves. Remove every `DummyZone` |
| Updates | Real status and Check now; Install shown as unavailable (§2.7) |
| Diagnostics | Selected device's own info; the Tailscale section replaces "Overlay address"; collector status; bundle download; audit log |
| New pages | **Processes**, **Storage** (disks, health, forecast), **Network** (interfaces, throughput, ports), **Security** (logins and failures), **Notes**. Group the Device nav sensibly (for example *Overview*, *System*, *Services*, *Manage*) and update `lib/nav.ts`, the command palette and breadcrumbs |
| Compare | A new fleet-level page for selecting 2–4 devices (INS-010) |
| Actions | Reboot through the helper. **Restart unit** appears only for allowlisted units, with a confirmation naming the unit and device. The UI must not be able to edit the allowlist |
| Command palette | "Check for updates" calls the real check. Remove "Send test alert" until M6, or route it to a real endpoint if delivery exists |

**Out of scope here,** and handled by the complete prompt: Fleet → Alerts, Fleet → Updates rollout, Fleet → Settings (alert rules, update policy) and the alerts bell, **apart from** whatever they can show from real local incidents. Those fleet screens may keep their `DummyZone` until M6 and M8, but must not leak sample data into any device page or widget.

## 4. Security requirements to verify specifically

- **Never readable by the browser:** secrets in the diagnostics bundle, process command lines (unless enabled, then redacted), log lines, notes rendered as HTML, and exported layouts.
- **Security events:** off by default, with explained consent.
- **Restart allowlist:** cannot be changed through `/api` or `/peer`. Crafted restart requests for unlisted units, or for Spudshell or Tailscale units, are refused by the helper.
- **Docker:** no mutation possible; the agent has no access to the socket.
- **Authentication:** unauthenticated requests to every `/api/v1/devices/...` route are rejected. Unpaired keys are rejected on `/peer/v1`.

## 5. Development and testing

- Test multi-device behaviour by running several agents on one machine, each with its own state directory and port (`docs/development.md`). Also test on any real tailnet devices you can reach. Report only results you observed.
- Unit tests run unprivileged. Tests that need root, systemd, Docker, SMART, the helper or a VM are labelled and run through one command (`make test-integration`).
- Required coverage:
  - every collector's supported, unsupported and disabled paths;
  - server-side log filtering;
  - quota expiry;
  - the history rollups;
  - the forecast calculation;
  - redaction (logs, processes, bundle);
  - pairing;
  - the proxy (including unreachable and stale);
  - allowlist enforcement;
  - Docker GET-only;
  - the auth gate;
  - API type drift.
- Measure the agent's CPU and memory with all collectors on (REL-003).

## 6. Definition of done

1. `grep -rn "DummyBanner\|DummyZone\|useFixture\|fixtures/" web/dashboard/src` returns **nothing in device-scope code**. Every fixture file used by device scope is deleted. Report any fixture that remains, and which fleet page uses it.
2. Every device page and every widget shows real data from the selected device, through the hub, **with PostgreSQL and the control server not running**.
3. With two or more agents paired, the switcher, fleet overview and every device page show each device's own data. Stopping one agent shows *offline*; blocking one path shows *unreachable from this hub*; old data shows *stale*.
4. Every §5.16 feature, SVC-004/005 and ACT-005 works as specified (SRS §11 items 20–22), with platforms that lack a feature showing *unsupported*.
5. Opt-ins default to off and are respected. Disabling a source offers keep or delete. Retention and quota are enforced.
6. Authentication gates the app, using real login, TOTP and recovery codes.
7. `make lint`, `make test`, `make build`, `npm run check` and `npm run build` pass. `make test-integration` has run, or each skipped part is listed with its reason. `git diff --check` passes.
8. Screenshots at 360px, 768px and 1280px wide, of every device page and the new pages, taken against real agents.

## 7. Documentation

- Update `README.md`, `docs/development.md` (new dev flow with no PostgreSQL and multi-agent), `docs/architecture.md` (replace §9 with the real layout, and document the transport and collector interfaces), `docs/management-runbook.md` (new pages, the restart allowlist CLI, security-event opt-in) and `docs/ui-design.md` (new pages and nav groups, the Status line).
- Mark completed items in `docs/prompts/complete-phase1-management.md`, so that the next session starts at the remaining milestones (alert delivery, update install and rollout, release pipeline, installer).

## 8. Handoff report

1. The definition-of-done table, with evidence for each item.
2. Every screen and widget, listed as **real** (and from which endpoint) or **remaining sample**, the latter only allowed on the fleet pages listed in §3.
3. The exact commands run and their results, including anything skipped.
4. Measured resource usage.
5. Changed files, dependencies added (with versions and licences), and design decisions, especially the transport, collector and record-envelope interfaces.
6. Remaining limitations, stated honestly.

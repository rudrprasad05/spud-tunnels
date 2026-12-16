# Spudshell Phase 1 architecture

**Source of truth:** [SRS v0.2](SRS.md). If this document and the SRS disagree, the SRS wins.
**Status:** this document describes the Phase 1 target design. The current codebase still implements the v0.1 prototype. §9 maps the current code to this design.
**v0.1 architecture:** [archive/v0.1/architecture.md](archive/v0.1/architecture.md). It is now Phase 2 reference material.

## 1. Overview

Phase 1 is a private management system for one owner's fleet of up to 10 Linux and macOS devices. Device-to-device transport is the owner's existing **Tailscale** tailnet. Spudshell does not build its own tunnel in Phase 1 (SRS §1.1, Appendix A).

Every device runs the same two components:

```
┌──────────────────────── device ────────────────────────┐
│  spudshell-agent  (unprivileged, user "spudshell")     │
│   ├─ collectors: metrics, logs, docker*, systemd,      │
│   │              health checks, OS status, tailscale   │
│   ├─ SQLite: telemetry, audit, layouts, local config   │
│   ├─ fleet-shared state replica                        │
│   ├─ HTTPS server: embedded web UI + owner API         │
│   ├─ mTLS client/server: agent-to-agent API            │
│   ├─ alert engine → Resend                             │
│   └─ update checker → GitHub Releases                  │
│            │ local socket (service account only)       │
│  spudshell-helper (root, minimal allowlist)            │
│   └─ install/rollback update · reboot ·                │
│      read-only docker filter · privileged reads        │
└────────────────────────────────────────────────────────┘
   * Docker data always goes through the helper (DCK-005)
```

There is no server, database or telemetry collector outside the devices. The only outbound connections are:
- to GitHub Releases, for update checks;
- to Resend, for alert email;
- to the local Tailscale daemon.

## 2. Hub-and-proxy access (SRS §3.2)

```
phone/laptop browser
   │ HTTPS (Tailscale *.ts.net cert), owner session cookie
   ▼
hub agent (any paired device the owner logged into)
   │ mTLS, both sides present pinned Ed25519 device keys
   │ request carries owner-session assertion + hub identity
   ▼
target agent (selected in the left-nav scope selector)
   └─ answers from its own SQLite; executes its own actions; writes its own audit log
```

- The browser only talks to the hub. Selecting a device changes the `deviceId` in API paths, and the hub forwards the request.
- Requests for the hub's own data are served locally through the same code path, so there is no special case for "local".
- Fleet views (overview, alerts, uptime) fan out from the hub to all peers in parallel with a per-peer timeout. Peers that don't answer are shown as *unreachable from this hub* or *stale* (UI-007, UI-008). They are never omitted.
- The hub may cache peer responses briefly for navigation. Cached entries are labelled with their age and never written to disk as authoritative data.

### 2.1 API shape

```
/api/v1/session                       login (password + TOTP), logout
/api/v1/fleet                         hub-assembled overview of all peers
/api/v1/devices/{deviceId}/...        proxied to target (or served locally)
    metrics, metrics/history, logs, docker, services, checks,
    os-status, tailscale, uptime, layout, links, diagnostics,
    optin, updates, actions/reboot
/api/v1/fleet-state/...               peers, credentials, alert settings, update policy
/peer/v1/...                          agent-to-agent only (mTLS); never reachable with a browser session
```

The agent-to-agent API is versioned (`/peer/v1`). Agents advertise their supported range in heartbeats. A hub talking to an older peer hides features that peer lacks (UPD-013).

## 3. Identity and pairing (SRS §5.2)

- **Device identity:**
  - `init` and `join` generate a random UUID (the immutable ID) and an Ed25519 key pair.
  - The private key stays in the agent's state directory: `0600`, owned by the service account.
  - The display name and Tailscale addresses are editable attributes, never identity.
- **Pairing:**
  1. The owner, logged in on device A, requests a pairing code (default lifetime 15 minutes, single use).
  2. On device B, `spudshell join <A-address>` reads the code from a non-echoing prompt. The code is never passed as a command-line argument.
  3. B connects to A over TLS and proves knowledge of the code with a PAKE-style or HMAC challenge. The code itself is never sent in clear and can't be brute-forced offline.
  4. A and B exchange and pin public keys.
  5. A sends B the current fleet-shared state.
  6. A propagates B's peer record to all reachable peers.
- **Unpairing:** removes the peer record fleet-wide. Agents then reject the removed key on `/peer/v1`.
- **Tailscale:** the agent reads local Tailscale status to suggest candidate peers and addresses (PEER-007), and to report the connection path (OSS-001). Tailnet membership never authorizes anything.

## 4. State model (SRS §3.3)

### 4.1 Device-local state (SQLite, per device)

| Data | Notes |
| --- | --- |
| Metric samples | Raw samples, plus downsampled rollups for longer ranges |
| Log index and records | Only for sources that are collected (not live-read) |
| Docker snapshots, unit state, health-check results | |
| Audit log | Append-only. Exempt from quota expiry until a separate audit retention period passes |
| Dashboard layout for this device, service links | |
| Opt-ins, retention, quota, listen address | |
| Alert incident state for local conditions | |
| Update history, migration backups | |

Quota enforcement deletes the oldest telemetry first across all telemetry tables (LOG-007). Storage use is measured, not estimated, after setup.

### 4.2 Fleet-shared state (replicated)

| Record | Contents |
| --- | --- |
| `peers` | Per device: ID, display name, addresses, public key, paired-at, removed flag |
| `owner_credentials` | Argon2id password hash, TOTP secret (encrypted at rest), recovery-code hashes, credential epoch |
| `alert_settings` | Recipient, Resend API key (secret), default rules, quiet hours, mutes, daily cap |
| `update_policy` | Channel, auto-update default, window, soak time, skipped versions |

- **Versioning:** each record carries a logical version (Lamport counter with device-ID tie-break; see SRS OI-3) and the ID of the device whose owner session originated the change.
- **Propagation:** on change, the agent pushes the record to all reachable peers. On reconnect, peers compare version vectors and pull anything newer.
- **Conflicts:** the higher version wins deterministically, and the losing value is written to the audit log (SEC-008).
- **Credential changes:** these increment the *credential epoch*. Each agent invalidates sessions issued under an older epoch (AUTH-005).

## 5. Authentication and sessions (SRS §5.3)

- Login requires the password and TOTP, or the password and a recovery code. Login is rate-limited per source and per device, with progressive delay, and every attempt is audited.
- Sessions are server-side on the hub. The cookie is `Secure`, `HttpOnly` and `SameSite=Strict`. Default timeouts are 12 hours idle and 7 days absolute. CSRF tokens are required on state-changing requests.
- On proxied requests, the hub attaches a short-lived assertion. It carries the session ID hash, credential epoch, hub device ID, expiry and nonce, and is signed with the hub's device key. The target verifies:
  - the hub is a paired peer;
  - the signature;
  - freshness;
  - the epoch.
- `spudshell auth reset` (root only) resets credentials locally, is audited, and propagates to peers (AUTH-007).
- **Accepted risk** (SRS §4.2): every agent holds the credential material and can issue assertions, so one compromised agent compromises the fleet. This is documented in [security-model.md](security-model.md).

## 6. Privileged helper (SRS SEC-005 to SEC-007)

The helper is a separate root service that listens on a Unix socket. Only the `spudshell` user can connect, and the helper checks the peer's credentials on every connection. It understands a fixed set of typed requests:

| Operation | Parameters |
| --- | --- |
| `update.install` | Path to an already verified, staged artifact plus the expected manifest hash. The helper re-verifies before swapping. |
| `update.rollback` | Target version, which must be locally retained |
| `system.reboot` | Request ID (already confirmed and audited by the agent) |
| `systemd.restart` | Exact unit name. The helper re-checks it against the root-owned restart allowlist and refuses Spudshell and Tailscale units (ACT-005) |
| `storage.scan` | Start a scan of a mount point or allowlisted folder, or view part of the last one (STM-001) |
| `storage.trash`, `storage.restore`, `storage.purge`, `storage.trash_list` | Only within the root-owned delete allowlist. Paths are resolved with `openat2` without following symlinks or crossing mounts (STM-002, STM-003) |
| `disk.health` | Disk device path from the helper's own enumeration. Runs `smartctl`/NVMe queries read-only (INS-002) |
| `docker.query` | One of `list`, `inspect`, `stats`, `events`, `logs`, with a container ID and bounded options. It never forwards raw API paths. |
| `read.*` | Enumerated privileged reads (for example SMART-free temperature sources, or journal access if group membership is not used) |

Unknown operations or parameters are rejected. The helper has no shell, no arbitrary exec and no arbitrary file write. Its only file mutations are the trash operations above.

## 7. Updates and releases (SRS §5.13, §6)

### Install layout

```
/opt/spudshell/
  versions/v1.4.0/{spudshell, spudshell-agent, spudshell-helper}
  versions/v1.5.0/...
  current -> versions/v1.5.0
  previous -> versions/v1.4.0
```

(On macOS the root is `/usr/local/spudshell` or equivalent.)

### Update flow

1. **Check:** every 6 hours ± jitter, or on demand. Fetch `manifest.json` and `manifest.json.minisig` for the channel.
2. **Verify:**
   - the minisign signature against the embedded keys;
   - that the manifest is fresh (not expired);
   - that the version is newer than the installed one (anti-rollback);
   - that the device's version is at least the manifest's `min_upgrade_from`.
3. **Download and verify:** download the platform artifact and check its SHA-256 against the manifest.
4. **Stage and swap:**
   - stage the artifact in `versions/<v>`;
   - the helper re-verifies it;
   - run the migration, after taking a backup if the migration is not reversible;
   - switch `current` atomically;
   - restart the services through systemd or launchd.
5. **Health gate:**
   - The helper waits up to N seconds for the new agent to report healthy: API responding, database readable, and peers contactable if they were before.
   - If it does not, the helper restores `previous`, restores the database backup, restarts, records the failure, and the agent sends an alert.
6. **Fleet rollout:**
   - The coordinating hub chooses the canary as the lowest-ID online device that isn't pinned, unless the owner picks one.
   - After the canary passes and the soak period ends, the remaining devices update in parallel within their windows.
   - A failed canary halts the rollout fleet-wide, through `update_policy` state.
7. **Alert suppression:** each device announces a maintenance state to its peers before restarting, which suppresses alerts for it (ALR-006).

The release signing and publishing procedure is in [release-process.md](release-process.md).

## 8. Alerts (SRS §5.12)

- Local conditions (disk, CPU or memory, temperature, containers, units, checks, update failure, quota, reboot required) are evaluated on the device and sent from it.
- **Offline detection:** heartbeats run every 30 seconds. A peer is *suspect* after 3 missed heartbeats and *offline* after the rule duration (default 10 minutes). The **sender** is the lowest-ID reachable peer that currently observes the device offline. Every observer computes the same choice independently, so normally exactly one email is sent. In a split partition, each side may send its own alert, which is accepted.
- **Incident handling:**
  - Each incident is keyed by (device, rule, subject) and has the states `firing` and `resolved`.
  - Repeat reminders are sent at the configured interval.
  - During quiet hours, non-critical alerts go into a digest.
  - Mutes and maintenance state suppress alerts.
- **Daily cap:** each sender counts its own sends and shares the count in heartbeats, so the fleet-wide cap is coordinated on a best-effort basis.
- **Delivery:** through Resend's HTTPS API, behind a small `Notifier` interface so other providers can be added later (ALR-001). Failed sends are retried with backoff and surfaced in the UI.

## 9. Codebase map (Phase 1 implemented)

| Area | Where | Notes |
| --- | --- | --- |
| Agent (unprivileged) | `cmd/spudshell-agent`, `internal/app` | Listens only on Tailscale addresses, port 7443. `SPUDSHELL_DEV_INSECURE_LISTEN=1` binds one loopback address and is refused in `-tags release` builds. Embeds the dashboard (`internal/webui`). |
| Privileged helper | `cmd/spudshell-helper`, `internal/helper` | Unix socket, newline-delimited JSON `v1`, typed ops only: `system.reboot`, `systemd.restart` (root-owned allowlist; Spudshell and Tailscale units refused), `docker.query` (GET only, env stripped), `disk.health`, `read.auth_events`, `read.sockets`. `--dry-run` logs instead of acting. |
| CLI | `cmd/spudshell` | `init`, `pair`, `join`, `device list/rename/remove`, `auth reset`, `actions allow-restart/deny-restart/list`, `status`, `doctor`, `logs`. Owner credentials are created here, never in the browser. |
| State | `internal/statedir`, `internal/store`, `internal/identity` | One state-directory resolver for every binary; SQLite (WAL, pure Go) with embedded migrations; permanent UUID + Ed25519 identity. |
| Fleet | `internal/fleet`, `internal/records`, `internal/transport` | `PeerTransport` interface (only `tailscale` exists); typed endpoints; signed, Lamport-versioned records with room for an owner signature; pairing with a 70-bit single-use code; 30 s heartbeats; outage observation. |
| API | `internal/api` | `/api/v1` (owner, session + CSRF), `/peer/v1` (mTLS, pinned keys), device-addressed `/api/v1/devices/{id}/…`; the hub serves its own device locally or proxies with the same handlers using a signed 30 s assertion. |
| Collectors | `internal/collectors`, `internal/settings` | Plugins reporting supported / unsupported / disabled / error; all off until opted in; per-source purge on disable (keep or delete). Rollups, retention, quota and storage forecast in `history.go`. |
| Alerts, updates | `internal/alerts`, `internal/updates` | Device-local evaluation and incidents (delivery is not built). Update status from GitHub Releases; Install is shown as unavailable. |
| Dashboard | `web/dashboard` | React + Vite; `src/lib/api.ts` is the only backend module. Fleet Settings (alert delivery, update policy) is the only sample-data area. |
| Frozen v0.1 / Phase 2 | `phase2/` | WireGuard, coordination and the v0.1 control server. Compiles and is tested, not built into releases. PostgreSQL is removed. |

### Known gaps

macOS collectors are not implemented (they report *unsupported*). The fleet-overview layout (WID-005), alert delivery, the update installer and owner-signed membership are not built.

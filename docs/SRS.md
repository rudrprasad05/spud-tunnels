# Spudshell Software Requirements Specification

**Version:** 0.2, revision 1 (2026-12-10: added §5.16 device insights, SVC-004 certificate checks and ACT-005 allowlisted unit restart)
**Status:** Phase 1 baseline (management plane over Tailscale)
**Supersedes:** v0.1 (archived at `archive/v0.1/SRS.md`)
**Target scale:** One owner and up to 10 devices per installation
**Primary platforms:** Linux and macOS
**Distribution:** Open source, released through GitHub

## 1. Purpose

Spudshell is a self-hosted, open-source management plane f or a small personal fleet of machines. It gives the owner one private, phone-friendly web UI from which every device's health, metrics, logs, containers, services and updates can be viewed, and it emails the owner when something needs attention.

This document is the scope boundary for implementation. New features are out of scope unless this document is deliberately revised (§13). Implementation details may change, but they must continue to satisfy the requirements and security boundaries below.

The key words **MUST**, **MUST NOT**, **SHOULD**, and **MAY** are normative.

### 1.1 Phasing

- **Phase 1 (this baseline):** the Spudshell agent and management UI. Device-to-device transport is provided by an existing Tailscale tailnet that the owner operates independently. Phase 1 MUST be production-ready: an owner can install, pair, monitor, receive alerts, and update the fleet while away from it.
- **Phase 2 (deferred):** Spudshell's own encrypted peer-to-peer network, coordination and relay service, replacing the dependency on Tailscale. These requirements are retained in Appendix A and are not part of Phase 1.
- **Deferred actions:** custom multi-step actions are retained in Appendix B and are not part of Phase 1. The built-in reboot action is in Phase 1 (§5.14).

Phase 1 interfaces (agent-to-agent API, UI, peer model) MUST be designed so that Phase 2 changes peer _addressing and transport_, not the UI or the management API.

## 2. Product goals

Phase 1 MUST:

1. Present the same private management UI on every supported device, usable from a desktop browser or a phone.
2. Let the owner log in once on any device and switch the UI's scope to any paired device from the navigation, without entering addresses, ports or per-device passwords.
3. Show fleet status, system metrics, logs, Docker status, service health and OS update status, with no central telemetry store.
4. Allow each device to opt in separately to each kind of management data collection.
5. Email the owner when devices, services or resources need attention, including when a device goes offline.
6. Keep Spudshell up to date across the fleet with verified, automatically rolled-back updates that require no manual scripts or downtime planning.
7. Offer a configurable dashboard built from a fixed catalog of built-in widgets.
8. Be safe to distribute as an open-source tool: hardened release signing, least privilege, and no telemetry sent to the project.

## 3. System boundary and architecture

### 3.1 Components

- **Agent:** a single service installed on each device. It collects local data, stores it locally, serves the web UI and the management API, talks to paired peer agents, sends alerts, and checks for updates. It runs as an unprivileged service account.
- **Privileged helper:** a minimal, separately installed local component that performs the few operations requiring elevated privileges (installing updates, rebooting, filtered read-only Docker access, and other operations listed in §7). It accepts requests only from the local agent.
- **Web UI:** a browser application embedded in and served by every agent.
- **Transport (Phase 1):** the owner's Tailscale tailnet. Spudshell does not configure, manage or depend on Tailscale's control plane beyond reading local status (§5.11).

### 3.2 Hub-and-proxy access model

The owner's browser talks only to the agent it is logged into (the **hub**). When the owner selects another device, the hub forwards the request over an authenticated agent-to-agent connection to that **target** agent. The target remains the sole authoritative source of its own data and the executor of any action on it.

```
Browser ──(TLS, owner session)──> hub agent ──(mTLS, pinned peer keys)──> target agent
```

Any paired device can act as a hub. There is no designated server.

### 3.3 State model

There is no central database. State is one of two kinds:

- **Device-local state:** metrics, logs, action and audit history, Docker data, health-check results, service links, the device's own dashboard layout, collection opt-ins, retention and quota. It MUST remain on the device that produced or owns it. Other devices MAY cache it temporarily for display only; such caches MUST be non-authoritative, bounded, and labelled with their age.
- **Fleet-shared state:** the peer list (device IDs, display names, addresses and pinned public keys), owner credentials (§5.3), alert settings and alert secrets, and fleet-wide update policy. It is copied to every paired device so that any device can act as a hub. Each fleet-shared record MUST be versioned. Changes MUST originate from an authenticated owner session, propagate to reachable peers promptly, and reach offline peers when they reconnect. A newer version replaces an older one; conflicting concurrent edits MUST be resolved deterministically and the conflict recorded in the audit log.

Each device MUST have a globally unique immutable identifier independent of its display name, IP address, hostname and keys.

## 4. Users and trust model

### 4.1 User model

- Each installation supports exactly one owner. Different people running Spudshell each operate their own independent fleet.
- Multi-user accounts, teams, roles and delegated administration are out of scope.
- Possession of a device alone MUST NOT grant authority over other devices; pairing requires an authenticated owner session (§5.2).

### 4.2 Trust boundaries

- Every agent has its own key pair. The private key MUST be generated on and never leave the device.
- Paired agents trust each other to relay authenticated owner requests. **Accepted risk:** compromise of any one paired agent can compromise the fleet's management plane, because owner credential material is replicated to every device and any agent can act as a hub. This is accepted for the single-owner Phase 1 and MUST be stated in user-facing security documentation.
- Being on the Tailscale tailnet MUST NOT be treated as identity. Tailnet membership is a reachability boundary only.
- The project (maintainers, GitHub) MUST NOT receive telemetry, usage data or fleet data from installations. Outbound connections are limited to the GitHub release check (§5.13), the configured alert provider (§5.12), and Tailscale's own local interfaces.

## 5. Functional requirements

### 5.1 Platforms and installation

**PLT-001** Phase 1 MUST support Linux on `amd64` and `arm64`, including Raspberry Pi-class hardware.

**PLT-002** Phase 1 MUST support macOS on Apple Silicon and Intel.

**PLT-003** Linux MUST receive the complete Phase 1 feature set. macOS MAY omit Linux-specific sources and operations (systemd journal and units, Docker where not present, OS-update status where no stable interface exists), and such omissions MUST be shown as "unsupported on this platform", not as errors.

**PLT-004** Installation MUST be possible using release artifacts and a single installation command obtained from the project's GitHub repository. The installer MUST verify the release signature (§6) before installing or executing any downloaded binary.

**PLT-005** The installer MUST create the unprivileged service account, install the privileged helper, and register the agent with the platform service manager (systemd on Linux, launchd on macOS) so that it starts at boot and restarts on failure.

**PLT-006** The agent SHOULD avoid distribution-specific runtime dependencies.

**PLT-007** Snap, Homebrew, apt, rpm or other package-manager distribution, Windows and native mobile clients are not Phase 1 deliverables.

**PLT-008** An uninstall command MUST remove the agent, helper, service registration and service account, and MUST ask separately whether to keep or delete stored local data and keys. Uninstalling MUST notify reachable peers so that the device is removed from the fleet, or MUST tell the owner to remove it manually if peers are unreachable.

### 5.2 Fleet setup and pairing

**PEER-001** The first device MUST be initialized through the CLI (`init`), which creates the fleet, the owner credentials (§5.3) and that device's identity.

**PEER-002** From an authenticated owner session on any paired device (UI or CLI), the owner MUST be able to generate a single-use, short-lived pairing code for a new device.

**PEER-003** The new device MUST join through the CLI by supplying the inviting device's address and the pairing code. Pairing MUST exchange and pin both devices' public keys, and MUST deliver the current fleet-shared state to the new device.

**PEER-004** Pairing codes MUST expire (default 15 minutes), MUST be resistant to replay and brute force, and MUST NOT reveal reusable owner credentials.

**PEER-005** A newly paired device MUST be propagated to all reachable paired devices, with its pinned key, as fleet-shared state.

**PEER-006** Each device MUST have a unique, editable display name. Duplicate or invalid names MUST be rejected with a clear correction path. Renaming MUST propagate and MUST NOT change the immutable identifier.

**PEER-007** Each peer record MUST store one or more addresses (Tailscale IP or MagicDNS name) that the owner can edit. The agent MAY suggest addresses or candidate peers from local Tailscale status, but MUST NOT add a peer without pairing.

**PEER-008** The owner MUST be able to remove (unpair) a device. Removal MUST propagate to reachable peers promptly and to offline peers on reconnect, after which the removed device's key MUST be rejected for agent-to-agent requests.

**PEER-009** Agents MUST exchange heartbeats with paired peers (default every 30 seconds) carrying liveness, version and summary health. Heartbeats MUST NOT carry or replace authorization.

### 5.3 Owner authentication

**AUTH-001** UI access MUST require the owner's password and a TOTP code.

**AUTH-002** `init` MUST create the password, enrol the TOTP secret (shown as a QR code and a text secret), and generate ten single-use recovery codes shown once.

**AUTH-003** Password hashes, the TOTP secret and recovery-code hashes are fleet-shared state, so the same credentials and one authenticator entry work on every paired device. They MUST be stored only in restricted storage and MUST be encrypted at rest where the platform permits. Plaintext passwords MUST never be stored.

**AUTH-004** Passwords MUST be hashed with a memory-hard algorithm (for example Argon2id) with per-credential salt.

**AUTH-005** Changing the password, re-enrolling TOTP or regenerating recovery codes MUST require re-authentication, MUST propagate fleet-wide, and MUST invalidate all existing sessions on every reachable device.

**AUTH-006** Login MUST be rate-limited with progressive delay per source and per device, and failed attempts MUST be written to the security audit log. Lockout MUST NOT permanently lock the owner out; recovery codes and local CLI recovery MUST remain available.

**AUTH-007** A local CLI recovery path MUST allow someone with root or admin access to the device to reset owner credentials. The reset MUST be audited and propagated.

**AUTH-008** Sessions MUST use secure, `HttpOnly`, `SameSite=Strict` cookies, MUST expire after a configurable idle time (default 12 hours) and absolute lifetime (default 7 days), and MUST be protected against CSRF.

**AUTH-009** The hub MUST forward the owner identity and session assertion on every proxied request. The target MUST accept proxied requests only from a paired agent key, and MUST record the originating hub in its audit log.

### 5.4 Private management UI

**UI-001** Every Linux or macOS agent MUST serve the same UI and navigation model.

**UI-002** By default the agent MUST listen only on its Tailscale interface address(es). It MUST NOT listen on public, ordinary LAN or wildcard addresses unless the owner explicitly changes this, and doing so MUST show a persistent warning.

**UI-003** The UI and all agent-to-agent APIs MUST use TLS. Browser-facing TLS SHOULD use certificates issued for the device's Tailscale (`*.ts.net`) name so that desktop and mobile browsers show no certificate warnings. If such a certificate is unavailable, the agent MUST fall back to a self-generated certificate and MUST explain how to enable Tailscale HTTPS. Agent-to-agent connections MUST use mutual TLS with pinned peer keys.

**UI-004** The left navigation MUST include a device scope selector listing every paired device with name and status. Selecting a device MUST switch all pages to that device's data without the owner entering an address, port or password.

**UI-005** The fleet overview MUST summarize every paired device, including at least: name, OS and architecture, online state, last seen, Tailscale connection path (§5.11), management opt-in state, Spudshell version and update state, health summary, and active alerts.

**UI-006** A device with management collection disabled MUST still appear in the fleet, with its management data shown as _disabled_, not missing or failed.

**UI-007** The UI MUST distinguish online, offline, unreachable-from-this-hub, stale, management-disabled and unsupported states wherever the evidence allows.

**UI-008** Cached or proxied data MUST show its age, and MUST be visibly marked stale once older than the expected refresh interval.

**UI-009** The UI MUST be fully usable on a phone in a mobile browser, down to a 360 CSS-pixel-wide viewport. This includes navigation, the device selector, fleet overview, alerts, logs, updates and reboot confirmation. Touch targets MUST be adequately sized, and no core workflow may require hover.

**UI-010** The fleet overview MUST put exceptions first: offline devices, active alerts, resource pressure, failing containers or services, failed updates, and pending reboots.

**UI-011** Every device MUST show a configurable list of **service links** (label, scheme, port, path), for example "Jellyfin → :8096". Links resolve against the device's Tailscale name so the owner never needs to remember ports. Service links are device-local state.

**UI-012** The UI MUST follow the Spudshell design system in `ui-design.md`, which is derived from the owner's Kana platform. It covers tokens, typography, shell and sidebar, device switcher, status language, interaction rules, charts and mobile behaviour. Fonts and all other UI assets MUST be served by the agent itself. The UI MUST NOT load fonts, scripts or styles from third-party CDNs.

### 5.5 Dashboards and widgets

**WID-001** Dashboards MUST be composed of widgets placed on a responsive grid. The owner MUST be able to add, remove, resize, reorder and configure widgets, and the layout MUST reflow sensibly on a phone.

**WID-002** Widgets MUST come from a fixed catalog of built-in types compiled into the agent. The Phase 1 catalog is:

- fleet status table;
- metric time-series chart;
- single-stat or gauge;
- log tail with a saved filter;
- Docker container list;
- systemd service status;
- health-check status;
- OS update status;
- active alerts;
- uptime history;
- service links;
- reboot action button (subject to §5.14 confirmation);
- top processes, disk health, storage forecast, throughput, listening ports, battery, failed units and timers, security events, and notes (§5.16).

**WID-003** A widget's configuration MAY reference a device, a metric, a filter or a check. It MUST NOT contain executable code, scripts or remotely fetched content.

**WID-004** Each device's own dashboard layout MUST be stored on that device (device-local state). It MUST therefore appear the same regardless of which hub is used to view it.

**WID-005** The fleet overview layout MUST be stored on the hub device. The owner MUST be able to export a layout as a file and import it on another device.

**WID-006** Each device MUST start with a sensible default layout. The owner MUST be able to reset to the default.

**WID-007** A widget whose data source is disabled, unsupported or unreachable MUST say so in place rather than disappearing or showing zeros.

**WID-008** Third-party widgets, remotely downloaded widget code, browser plugins and a widget marketplace are out of scope.

### 5.6 Management opt-in

**MGT-001** Pairing and fleet visibility (online state, version, Tailscale status) are mandatory for a paired device. Management data collection is a separate per-device opt-in.

**MGT-002** Collection MUST default to disabled unless the installer explicitly asks and receives confirmation.

**MGT-003** The owner MUST be able to enable or disable each of these independently, from the UI and the CLI:

- metrics;
- logs;
- Docker visibility;
- service and health checks;
- OS update status;
- process list;
- disk health;
- listening ports;
- login and security events;
- reboot;
- unit restart.

**MGT-004** Disabling a source MUST stop new collection and MUST offer a separate choice to retain or delete data already stored.

**MGT-005** Setup and the opt-in UI MUST explain the privacy and storage implications of each source before it is enabled.

### 5.7 Metrics

**MET-001** An opted-in Linux device MUST expose CPU utilization, memory utilization, storage utilization per mounted filesystem, uptime, load and available temperature sensors.

**MET-002** An opted-in macOS device MUST expose CPU, memory, storage and uptime. Temperature is required only where a stable, safe interface exists.

**MET-003** Metrics MUST be stored locally on the producing device and MUST follow the configured retention and quota.

**MET-004** The UI MUST show fleet-level summaries and a selected device's current and recent metrics.

**MET-005** Missing or unsupported sensors MUST be labelled unsupported and MUST NOT be reported as zero.

### 5.8 Logs

**LOG-001** The Linux agent MUST provide a unified log view. The candidate sources are:

- the system journal;
- configured application log files;
- Docker container logs;
- Spudshell agent, security, update and audit logs.

The final Phase 1 source list is an open issue (§12, OI-1). Spudshell's own agent, security and audit logs are required regardless.

**LOG-002** Logs MUST remain on the device that produced or collected them. There is no central log ingestion.

**LOG-003** The UI MUST support filtering by device, source, service or container, severity where available, time range, and free-text search.

**LOG-004** Every displayed record MUST retain its timestamp, device, source and available severity.

**LOG-005** Default retention MUST be seven days, configurable per device during and after setup.

**LOG-006** Setup MUST estimate expected storage use from observed or user-provided volume before confirming retention, labelled as an estimate. After setup, the UI MUST show actual usage against the quota.

**LOG-007** Each device MUST enforce a configurable storage quota covering all retained telemetry. It MUST expire the oldest data first rather than exhaust the filesystem.

### 5.9 Docker overview

**DCK-001** Docker integration is monitoring-only.

**DCK-002** The UI MUST show Docker daemon availability and containers with name, image, state, health when available, restart count, CPU and memory use.

**DCK-003** Recent container logs MUST be available in the unified log viewer when log collection is enabled.

**DCK-004** Spudshell MUST NOT create, delete, start, stop, restart, update or exec into containers.

**DCK-005** Because Docker socket access is equivalent to root, the agent MUST NOT be given direct access to the Docker socket. Docker data MUST be obtained through the helper, or through an equivalent filter that permits only read-only list, inspect, stats, events and logs operations.

### 5.10 Services and health checks

**SVC-001** On Linux, the owner MUST be able to configure a watch list of systemd units. Spudshell shows each unit's active, sub and failed state and recent restarts.

**SVC-002** The owner MUST be able to configure HTTP(S) and TCP health checks on a device: target, interval, timeout, expected status or response. The device that owns the check runs it and stores the results locally.

**SVC-003** Health-check and unit state changes MUST be usable as alert conditions (§5.12).

**SVC-004** Health checks MUST include a TLS certificate check type. It reports the days until the certificate expires and whether its chain is valid for the given name, with warning and failure thresholds (default 21 and 7 days).

**SVC-005** On Linux, failed systemd units MUST be detected automatically, in addition to the watch list. Systemd timers MUST show their last trigger, last result and next run, so that a stale scheduled job (for example a backup) is visible.

### 5.11 Connectivity and OS status

**OSS-001** Each agent MUST report its local Tailscale status where readable: running or stopped, tailnet IP, and per-peer connection path (direct, relayed or offline). The UI MUST show the path between the hub and each device. This replaces v0.1 NET-106 for Phase 1.

**OSS-002** On Linux, an opted-in device MUST report the number of pending OS package updates (with security updates counted separately where the package manager allows) and whether a reboot is required. Support MUST cover apt- and dnf-based systems. Other package managers MAY report unsupported.

**OSS-003** OS update status is read-only. Spudshell MUST NOT install OS packages in Phase 1.

**OSS-004** Each device MUST record uptime history: boot times locally, and offline periods as observed by peers. The UI MUST show an availability timeline and an uptime percentage over selectable periods.

### 5.12 Alerts

**ALR-001** Spudshell MUST deliver alerts by email through Resend, using an owner-supplied API key and recipient address held as fleet-shared state. The key MUST be stored as a secret (§7, SEC-004) and SHOULD be a send-only key. The delivery mechanism SHOULD be behind an interface so that other providers can be added later without redesign.

**ALR-002** Phase 1 alert rules MUST include at least:

- device offline (peer-observed, default after 10 minutes);
- filesystem usage above a threshold (default 90%);
- sustained memory or CPU pressure;
- temperature above a threshold where supported;
- container unhealthy, exited unexpectedly or restart-looping;
- watched systemd unit failed;
- health check failing;
- Spudshell update failed or rolled back;
- telemetry quota nearly exhausted;
- reboot required (informational).

Each rule MUST have an on/off switch and adjustable thresholds and durations. Defaults MUST apply fleet-wide and MAY be overridden per device.

**ALR-003** Device-local conditions MUST be evaluated and sent by the device itself. A device-offline alert MUST be sent by a peer. To avoid duplicates, exactly one peer MUST send it, chosen deterministically from the reachable peers that observe the outage (for example the reachable peer with the lowest immutable ID).

**ALR-004** Alerts MUST be grouped by incident: one email when a condition starts and one "resolved" email when it clears, with repeat reminders at a configurable interval (default 24 hours, or off) while it persists.

**ALR-005** The owner MUST be able to configure quiet hours, during which non-critical alerts are held and sent as one digest afterwards. The owner MUST also be able to mute a device or the whole fleet for a set duration.

**ALR-006** Alerts MUST be suppressed automatically for a device during a Spudshell update or a Spudshell-initiated reboot, plus a grace period. The alert MUST fire if the device does not return within the expected time.

**ALR-007** The agent MUST enforce a daily send cap (default 50 emails per fleet per day, coordinated best-effort) to stay within provider limits. When the cap is reached, it MUST send one final email stating that alerts are being suppressed.

**ALR-008** Alert emails MUST name the device and its immutable ID, the condition, the time and the current value. They MUST link to the relevant UI page, and MUST NOT include log contents, secrets or credentials.

**ALR-009** The UI MUST show active and recent alerts fleet-wide, and MUST provide a "send test alert" button.

**ALR-010** If email delivery fails, the failure MUST be logged, retried with backoff, and shown in the UI.

### 5.13 Spudshell updates

**UPD-001** Each agent MUST periodically check the project's GitHub Releases for newer versions on its configured channel (default every 6 hours, with jitter). The owner MUST be able to trigger "check now" per device and fleet-wide from the UI or CLI. The check MUST NOT send any identifying or telemetry data beyond what an anonymous HTTPS request requires.

**UPD-002** Channels MUST include `stable` (default) and `prerelease`.

**UPD-003** Before installing, the agent MUST verify the release per §6. An artifact that fails verification MUST be discarded, audited and alerted on.

**UPD-004** Installation MUST be performed by the privileged helper:

1. stage the verified artifact in a new versioned directory;
2. switch it into place atomically;
3. restart through the service manager.

No manual scripts, service shutdowns or reconfiguration may be required. Device-local data, configuration and keys MUST survive updates.

**UPD-005** After an update the new version MUST pass a health check (process up, API responding, local storage readable, peers contactable where previously contactable) within a bounded time. Otherwise the helper MUST automatically restore the previous version, restart it, record the failure and send an alert.

**UPD-006** At least the previous version MUST be retained locally to support rollback. The owner MAY manually roll back to a locally retained version.

**UPD-007** Agents MUST refuse to install a version older than the installed one through automatic or remote update (anti-rollback), except for an explicit, owner-initiated rollback to a locally retained version.

**UPD-008** Auto-update MUST be on by default on the `stable` channel. It MUST be possible to turn it off per device and fleet-wide.

**UPD-009** Automatic updates MUST run only in a configurable maintenance window (default 03:00–05:00 device local time).

**UPD-010** Fleet updates, whether automatic or triggered with "update all", MUST be staged: one canary device first, then the remaining devices only after the canary passes its health check and a soak period (default 1 hour for automatic updates, configurable for manual ones). A failed canary MUST halt the rollout.

**UPD-011** The owner MUST be able to skip a specific version, and to pin a device to its current version.

**UPD-012** Database or configuration migrations MUST be versioned. They MUST either be reversible or take a backup before running, so that rollback (UPD-005) restores a working state.

**UPD-013** The agent-to-agent API MUST be versioned. Agents MUST interoperate across at least one minor version of skew, and the UI MUST show "peer on older version, some features unavailable" instead of failing.

**UPD-014** The UI MUST show each device's installed version, available version, channel, auto-update state, last check, last result and update history.

**UPD-015** The updater updates Spudshell only, meaning the agent, the helper and the embedded UI.

### 5.14 Reboot, service restart and ending processes

**ACT-001** Spudshell MUST NOT expose a general interactive shell, arbitrary command prompt or browser terminal.

**ACT-002** Phase 1 has exactly four actions: reboot (ACT-003, ACT-004), restarting an allowlisted systemd unit (ACT-005), ending a process (ACT-006) and managing files in allowlisted folders (STM-002). All are performed by the privileged helper, and only if the action is enabled on the target device (MGT-003).

**ACT-003** Reboot MUST require a confirmation that shows the target's display name and immutable ID, and asks the owner to retype the display name.

**ACT-004** Each reboot request MUST be audited on the target, recording the requesting owner, the originating hub, the time and the outcome. The device MUST report back when it returns, or an offline alert MUST follow (ALR-006).

**ACT-005** On Linux, the owner MAY restart a systemd unit from the UI only if that unit is on the target device's **restart allowlist**.

- The allowlist MUST be editable only through the local CLI, as root, on the target device (`spudshell actions allow-restart <unit>`). It MUST NOT be editable from the UI or through a hub. A compromised browser session or peer therefore cannot widen it.
- The confirmation MUST name the unit and the device.
- The helper MUST re-check the allowlist and accept only exact unit names, with no globs or templates unless they are listed literally.
- Each request MUST be audited as in ACT-004, and the unit's resulting state shown.
- Units belonging to Spudshell itself, and to Tailscale, MUST NOT be restartable this way.

**ACT-006** On Linux, the owner MAY end a process shown on the Processes page, with SIGTERM or SIGKILL, if "Allow ending processes" is enabled on the target device.

- The request MUST name the process by pid and start time. The helper MUST hold a pidfd and re-check the start time before signalling, so a reused pid is never signalled.
- The confirmation MUST name the process, its pid and the device.
- PID 1, kernel threads, and Spudshell's and Tailscale's own processes MUST NOT be ended this way.
- Each request MUST be audited as in ACT-004, and whether the process exited shown.

### 5.15 Diagnostics and audit

**DIAG-001** Each device MUST have a diagnostics page showing:

- agent and helper versions;
- uptime;
- update history;
- telemetry storage against quota;
- certificate status;
- Tailscale status;
- peer connectivity;
- recent agent errors;
- alert delivery status.

**DIAG-002** Security-relevant events MUST be written to the target device's local audit log. These include logins and failures, credential changes, pairing and removal, opt-in changes, update installs and rollbacks, reboot requests, listen-address changes and fleet-shared state conflicts.

**DIAG-003** The CLI MUST provide `status`, `doctor` (self-checks with suggested fixes) and log access for local troubleshooting.

**DIAG-004** The agent MUST be supervised by the service manager and restarted on crash. Repeated crash loops MUST be visible to peers and alerted on.

**DIAG-005** User documentation MUST describe break-glass access (for example Tailscale SSH or ordinary SSH) for when the agent itself is unavailable. Spudshell does not provide this access itself.

### 5.16 Device insights

All data in this section is read-only, collected and stored on the device it describes, covered by MGT-003 opt-ins, and labelled _unsupported_ where a platform cannot provide it.

**INS-001 Processes.** An opted-in device MUST show its top processes by CPU and by memory (default top 10, refreshed with metrics): PID, user, process name, CPU %, memory and uptime.

- Full command lines MUST NOT be shown by default, because arguments often contain secrets.
- If the owner enables command lines for a device, they MUST pass through the same redaction as logs (SEC-004).

**INS-002 Disk health.** On Linux, an opted-in device MUST show, for each physical disk where available:

- SMART or NVMe overall health;
- temperature;
- power-on hours;
- the key failure indicators: reallocated, pending and uncorrectable sectors, or NVMe media errors and percentage used.

Disk health is read through the helper. Disks or platforms without these interfaces MUST be shown as unsupported. Health changes MUST be usable as alert conditions.

**INS-003 Storage forecast.** For each filesystem with at least 24 hours of history, the UI MUST show the projected days until full, from the trend over the last 7 days. The projection MUST be labelled as an estimate, and MUST read "not filling" when usage is flat or falling.

**INS-004 Load and pressure.** Load average (1, 5 and 15 minutes) MUST be collected with metrics. On Linux, pressure-stall information (PSI) for CPU, memory and I/O MUST be collected where the kernel provides it.

**INS-005 Throughput.** An opted-in device MUST record network receive and transmit **rates** per interface, and disk read and write rates per physical disk, as time series with the same retention as other metrics. Cumulative counters alone are not sufficient.

**INS-006 Listening ports.** An opted-in device MUST list its listening TCP and UDP sockets: protocol, bound address, port and owning process name. The list MUST flag sockets bound to all interfaces. It MUST suggest a service link (UI-011) for ports that answer HTTP or HTTPS. The owner confirms a suggestion before it is saved.

**INS-007 Battery and power.** Devices with a battery MUST show charge, charging state, health or design capacity, and cycle count where available, on Linux and macOS. Devices without one MUST NOT show an empty battery panel.

**INS-008 Login and security events.** On Linux, an opted-in device MUST summarize:

- recent successful logins (user, source address, method, time);
- authentication-failure counts per source over 24 hours and 7 days;

from the journal or auth log. These events are sensitive. This source MUST default to off, MUST be explained at opt-in, and MUST follow log retention and quota.

**INS-009 Owner notes.** Each device MUST have a free-text notes field (for example location, purpose, hardware details), stored on that device. Notes MUST be rendered as plain text, never as HTML.

**INS-010 Comparison.** The UI MUST allow two to four devices to be compared side by side: their current metrics, and the same metric over the same time range on one chart.

**INS-011 Diagnostics bundle.** The owner MUST be able to download a diagnostics bundle for a device. It contains versions, configuration with secrets removed, recent agent logs, collector status and storage usage. It MUST pass redaction (SEC-004), and generating it MUST be audited.

### 5.17 Storage map and file deletion

All of this is Linux only. Other platforms report _unsupported_.

**STM-001** If "Storage map" is enabled on a device (MGT-003; off by default), the owner MUST be able to scan a filesystem or an allowlisted folder and see which folders and files use the space. The scan runs on request in the privileged helper, stays on one filesystem, never follows symlinks, uses bounded memory and stores nothing on disk. File contents MUST NOT be read.

**STM-002** If "Allow deleting files" is enabled on a device (off by default), the owner MUST be able to move a file or folder to a trash, restore it, or delete it permanently from the trash. Restore MUST NOT overwrite anything. Nothing is purged automatically. Trashing and purging MUST require a confirmation that names the item and the device and asks the owner to retype the item's name. Every request MUST be audited.

**STM-003** Deletion MUST be limited by these rules, all enforced by the helper:

- Only items inside a folder on the device's **delete allowlist** may be trashed. The allowlist starts empty, is owned by root, and is edited only through the local CLI (`spudshell actions allow-delete <folder>`), never from the UI or a hub.
- `/`, system folders, Spudshell's and Tailscale's files, the temporary folders and the top-level folders `/home`, `/root`, `/var`, `/srv`, `/mnt`, `/media` and `/opt` are refused even if listed.
- An allowlisted folder itself, anything that is or contains a mount point, and any path through a symlink are refused.
- The item MUST still be the one the owner was shown (same device and inode).
- Each allowlisted folder has its own trash, owned by root with mode 0700.

## 6. Release and supply-chain requirements

Spudshell is distributed as open source, and every installation trusts the project's releases. These requirements apply from the first public release.

**SUP-001** Each release MUST publish a manifest listing version, channel, release time, minimum supported upgrade-from version, and the SHA-256 hash of every artifact. Agents and the installer MUST verify every artifact against this manifest.

**SUP-002** The manifest MUST be signed with an Ed25519 release key (for example minisign or signify format). The private release key MUST be held offline by the maintainer, SHOULD be on a hardware token, and MUST NOT be stored in GitHub, CI secrets or any online system.

**SUP-003** Release flow:

1. CI builds the artifacts and a draft release.
2. The maintainer verifies the CI outputs locally, by reproducible rebuild where available and by provenance check otherwise.
3. The maintainer signs the manifest offline.
4. The maintainer uploads the signature and publishes.

Compromise of the GitHub account or CI MUST NOT, by itself, allow a release that agents will install.

**SUP-004** CI SHOULD publish build provenance attestations for each artifact. Builds SHOULD be reproducible so that third parties can verify artifacts independently.

**SUP-005** Agents and the installer MUST embed the release public key(s). Key rotation MUST be supported: a new key is accepted only through a rotation statement signed by the current key. Agents MUST support at least two trusted keys during rotation. The rotation and compromise-recovery procedure MUST be documented.

**SUP-006** The manifest MUST include an expiry or freshness mechanism, so that a stale but validly signed manifest cannot be used to hold agents on an old vulnerable version indefinitely. Agents MUST alert when they cannot obtain a fresh manifest for an extended period (default 14 days).

**SUP-007** The repository MUST:

- enforce two-factor authentication for maintainers;
- protect release tags and the default branch;
- pin third-party CI actions to commit SHAs;
- run dependency and vulnerability scanning in CI.

**SUP-008** The project MUST publish the release public key and its fingerprint in the repository and documentation, with manual verification instructions. It MUST also publish a security policy with a vulnerability-reporting contact.

**SUP-009** The installation command MUST verify the manifest signature using the embedded public key before executing any downloaded binary. How the installer obtains a trustworthy verifier is an open issue (§12, OI-2), but it MUST NOT degrade to checksum-only verification without the owner explicitly opting out.

## 7. Security requirements

**SEC-001** Under default configuration, the UI and API MUST be unreachable except through the Tailscale interface.

**SEC-002** Every UI request MUST be authenticated by an owner session. Every agent-to-agent request MUST be authenticated by a pinned peer key. An IP address, including a tailnet address, MUST NOT be treated as identity.

**SEC-003** Communications MUST provide confidentiality, integrity and replay resistance.

**SEC-004** Private keys, owner credential material, the Resend API key and pairing codes MUST be stored in restricted storage readable only by the service account (or the helper where required). They MUST never appear in logs, alerts, diagnostics output, exported layouts or URLs.

**SEC-005** The agent MUST run without root. Privileged behaviour MUST be isolated in the helper behind a minimal, locally enforced interface.

**SEC-006** The helper MUST accept requests only from the local agent's service account, and MUST reject unknown operations and parameters. Its Phase 1 operations are limited to:

- install a verified update artifact;
- roll back to a retained version;
- reboot;
- filtered read-only Docker queries;
- restart an allowlisted systemd unit (ACT-005);
- send SIGTERM or SIGKILL to one process named by pid and start time (ACT-006);
- read-only disk health queries (INS-002);
- scanning for the storage map (STM-001), and trashing, restoring and purging within the delete allowlist (STM-002, STM-003);
- privileged reads needed for metrics, logs, OS status, processes, listening ports or security events, enumerated in implementation documentation.

**SEC-007** The helper MUST NOT provide general-purpose command execution, arbitrary file writes or destructive filesystem operations. The only exception is STM-002, within the limits of STM-003.

**SEC-008** Fleet-shared state MUST be accepted only from paired peers and only when it carries a valid owner-session origin. Unauthenticated data MUST NOT overwrite it.

**SEC-009** Secrets MUST NOT be accepted as URL or query parameters.

**SEC-010** Cryptography, TLS and password hashing MUST use established, reviewed libraries, not novel designs.

**SEC-011** User-facing documentation MUST state the accepted risks in §4.2 and the limits of Phase 1 security plainly.

## 8. Reliability and performance requirements

**REL-001** The system MUST support one owner and 10 simultaneously paired devices.

**REL-002** Failure of one device MUST NOT prevent the owner from viewing other reachable devices through any other hub.

**REL-003** Local telemetry collection MUST use bounded CPU, memory, disk and file handles, and MUST apply backpressure or sampling under load. On Raspberry Pi-class hardware, the agent SHOULD use under 5% of one core and under 150 MB of RSS at steady state with collection enabled.

**REL-004** The UI SHOULD show current fleet state within ten seconds under normal conditions.

**REL-005** The agent MUST tolerate network partitions and reconcile fleet-shared state when connectivity returns.

**REL-006** Telemetry storage MUST survive unclean shutdown without corruption that prevents the agent starting. Corrupt telemetry MAY be discarded, and the discard audited.

## 9. User experience requirements

1. The normal workflow MUST NOT require remembering an IP address, port or per-device password.
2. A device's display name and immutable ID MUST be visible before any action or destructive change is confirmed.
3. Stale, unsupported, disabled, unreachable and relayed states MUST be expressed in plain language.
4. Device pages MUST use a consistent layout and navigation so that switching devices requires no relearning.
5. Every core workflow MUST work on a phone (UI-009).
6. Setup MUST explain the privacy and storage implications of each management source before opt-in.

## 10. Phase 1 non-goals

The following are outside Phase 1 and MUST NOT be added incidentally:

- Spudshell's own tunnel, coordination service or relay (Appendix A).
- Custom or multi-step actions (Appendix B). Restarting allowlisted systemd units _is_ in Phase 1 (ACT-005).
- Any process, container or file mutation other than ACT-002's four actions.
- Multi-user support, RBAC, organizations or external identity providers.
- Windows clients and native mobile apps.
- Package-manager publication.
- Public exposure of the management UI.
- Centralized metrics or log storage.
- A general remote shell, SSH replacement or browser terminal.
- Docker or container lifecycle management.
- OS package installation or OS upgrades.
- Third-party widgets, a plugin marketplace or remote widget code.
- Alert channels other than email via Resend.
- Kubernetes management.
- Enterprise compliance certification or hostile-environment hardening claims.

## 11. Phase 1 acceptance criteria

Phase 1 is complete only when all of the following are demonstrated on real hardware:

1. A fresh device is installed with the single install command, which verifies the release signature; a tampered artifact or signature is rejected.
2. Ten devices (or the full available test fleet) are paired with single-use, expiring codes; an expired or reused code is rejected.
3. Logging in on one device with password and TOTP gives access to every paired device through the scope selector, with no other credentials.
4. Login works with a recovery code; credential change invalidates sessions fleet-wide.
5. The UI is unreachable on the devices' LAN and public interfaces under default configuration.
6. The UI is fully usable from a phone over Tailscale with a trusted certificate: fleet overview, device switch, logs, alerts, updates and reboot.
7. A management-disabled device appears in the fleet without exposing metrics or logs.
8. An opted-in Linux device shows the required metrics, the agreed log sources, read-only Docker status, watched units, health checks and OS update status.
9. The UI and API cannot run an arbitrary command or mutate Docker resources. The agent account has no direct Docker socket access.
10. Default seven-day retention, a changed retention, a storage estimate, quota enforcement and oldest-first expiry are shown.
11. A custom dashboard is built, persisted on its device, viewed identically from another hub, exported and imported.
12. Alert emails are delivered via Resend for a disk threshold, a failing health check and a device powered off. The device-offline email is sent exactly once, and "resolved" emails follow. Quiet hours and muting suppress as specified.
13. A signed update rolls out automatically in the maintenance window: canary first, then the fleet, with no manual steps and no alert noise.
14. A deliberately broken update is automatically rolled back on the canary, the rollout halts, and an alert is sent.
15. A downgrade and an unsigned or wrongly signed release are both refused.
16. Reboot is confirmed by retyping the name, audited, alert-suppressed during the reboot, and reported on return.
17. Uninstall removes the device from the fleet and honours the keep/delete-data choice.
18. Linux `amd64`, Linux `arm64` on Raspberry Pi-class hardware, and macOS (Apple Silicon and Intel) complete the platform test matrix.
19. A staging device on the `prerelease` channel has received at least one full release cycle before the first stable release.
20. An opted-in Linux device shows real data for:
    - processes, with command lines hidden by default;
    - disk health, or _unsupported_ where unavailable;
    - storage forecast;
    - load and PSI;
    - network and disk throughput rates;
    - listening ports, with link suggestions;
    - failed units and timers;
    - login and security events;
    - TLS certificate checks.

    A laptop shows battery data. Notes, comparison and the diagnostics bundle work. The bundle contains no secrets.

21. An allowlisted unit can be restarted from the UI with confirmation, and the restart is audited. A unit that is not on the allowlist, and Spudshell or Tailscale units, are refused even if the request is crafted by hand. The allowlist cannot be changed from the UI or through a hub.
22. No screen in the device-management area uses sample data: `web/dashboard/src/fixtures/` contains no device-scope fixtures, and no device page renders `DummyBanner` or `DummyZone`.

## 12. Open issues

- **OI-1 Log sources:** finalize which LOG-001 sources ship in Phase 1, and the default collection set.
- **OI-2 Installer verification:** how the one-line installer verifies a signature without assuming a preinstalled verifier. Options: a small, separately signed static verifier; a published checksum of the installer itself; or documented manual verification.
- **OI-3 Fleet-shared conflict resolution:** the exact versioning scheme (for example a Lamport clock with device-ID tie-break).
- **OI-4 Resend without a verified domain:** sending is limited to the Resend account's own address. This is acceptable for Phase 1, and documentation should explain how to add a domain.

## 13. Scope-change rule

A capability is not in scope merely because the architecture could support it. Adding a capability requires:

1. updating the applicable requirements and non-goals in this document;
2. documenting its security and distributed-systems implications;
3. adding objective acceptance criteria; and
4. explicitly deciding what existing work, schedule or requirement it displaces.

If a feature is not required by this document, it SHOULD be deferred.

---

## Appendix A — Deferred: Spudshell private network (Phase 2)

Retained from v0.1 for Phase 2 planning. These requirements are not part of Phase 1. When Phase 2 starts, they will be revised against the Phase 1 peer model (§5.2) rather than adopted verbatim.

- **Planes:** a data plane (end-to-end encrypted device traffic, direct where possible, relayed otherwise without exposing plaintext), a coordination plane (a small public rendezvous and relay service assisting enrollment, endpoint discovery, NAT traversal and relaying, never the authoritative executor of management actions), and the management plane defined in this document.
- **Owner authority:** an owner cryptographic identity signs membership, naming, configuration and revocation. The coordination service MUST NOT hold credentials sufficient to impersonate the owner or a device.
- **NET-101–107:** WireGuard-class established tunneling; all-to-all policy; direct connectivity across typical NAT; encrypted relay fallback; continued operation during coordination outage while cached state is valid; UI shows direct, relayed, offline or unknown; stable private addresses with automatic conflict resolution.
- **ENR-001–006:** CLI enrollment with single-use, short-lived, replay-resistant invitations; signed membership delivery; prompt revocation propagation; revoked devices rejected even if they know peer addresses.
- **NAM-004:** a private DNS namespace (for example `pi-home.spud`).
- **REL:** coordination outage MUST NOT terminate established direct tunnels; reconcile signed state after partitions.
- **Phase 2 non-goals:** a fully coordination-free network; HA coordination clusters or multi-region relays; subnet routing, exit nodes or site-to-site gateways; fine-grained network ACLs.

## Appendix B — Deferred: custom actions

Retained from v0.1 for a later phase:

- A custom action is a locally installed, versioned definition with an immutable ID or content hash, declared parameters, timeout, privilege level and description.
- Editing an action requires re-approval. The browser cannot alter approved executable content.
- Actions run unprivileged unless a narrow helper capability is required. There is no general privileged shell and no unrestricted `rm`.
- Each execution records owner, target, version, sanitized parameters, times, outcome, exit status and bounded output.
- Output size and runtime are limited, and secrets are redacted and never passed in URLs.
- Restarting an allowlisted systemd unit has moved into Phase 1 (ACT-005).

## Appendix C — Implementation decisions (informative)

These decisions record the chosen direction. They are not requirements, and they may change if the requirements above remain satisfied.

- The agent is a single Go binary per platform (`linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`), with the web UI embedded.
- Telemetry, layouts and local state are stored in SQLite on each device.
- The web UI is React 19 + Vite, built as a static single-page app, using Tailwind CSS 4, shadcn/ui (Radix), TanStack Query and Table, React Hook Form + Zod, cmdk, lucide-react, sonner and @dnd-kit. This is the same stack as the Kana platform, so its design-system primitives can be ported directly (`ui-design.md` §12). It replaces the v0.1 SvelteKit dashboard.
- The privileged helper is a separate small binary, invoked over a local socket restricted to the service account.
- The agent listens on a single default port, `7443/tcp`, which serves both the UI and the agent-to-agent API.
- Browser TLS uses `tailscale cert` for the device's `*.ts.net` name, which requires HTTPS to be enabled in the owner's tailnet.
- Releases are built by GitHub Actions; the manifest is signed offline with minisign, ideally using a hardware-backed key.

## Related documents

See `architecture.md`, `ui-design.md`, `management-runbook.md`, `networking-runbook.md`, `release-process.md`, `security-model.md`, `development.md` and `prompts/build-management-phase1.md`. The v0.1 documents are archived in `archive/v0.1/`.

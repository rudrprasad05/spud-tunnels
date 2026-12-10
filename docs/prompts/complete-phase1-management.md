# Implementation prompt: complete Spudshell Phase 1 (fully working management plane)

You are working in the Spudshell repository. Your job is to take Phase 1 from its current state to a **fully working, installable, self-updating management system**, as defined in `docs/SRS.md` v0.2.
- When you finish, the owner must be able to install Spudshell on their devices, log in from their phone, see real data for every device, receive real alert emails, and receive signed updates.
- Every screen in the UI must show real data. No sample data or fixtures may remain.

Do not stop at a design, scaffold, mock or partial slice. Do not declare completion while any item in "Definition of done" is unmet. If something truly cannot be done in this environment (for example, it needs the owner's hardware or offline signing key), finish everything around it and list it under "Owner-only steps" with exact instructions.

This prompt supersedes `docs/prompts/build-management-phase1.md`.

**Order:** run `docs/prompts/device-management-live.md` first. It delivers M0–M5 and M7 for device management, plus SRS §5.16. When it is done, this prompt continues with the remaining work: M6 alert delivery, M8 updates and release, M9 hardening, and the fleet pages. Check its handoff report and skip whatever it marked complete.

## 0. Read first, then check preconditions

Read:
- `docs/SRS.md`, the requirements and the source of truth;
- `docs/architecture.md`, the design (§9 maps the current code);
- `docs/ui-design.md`, the UI rules, which every new or changed screen must follow;
- `docs/security-model.md`;
- `docs/release-process.md`;
- `docs/management-runbook.md`, which the finished system must match;
- `docs/networking-runbook.md`;
- `docs/development.md`.

Check these preconditions:
1. **The UI rebuild (`docs/prompts/rebuild-management-ui.md`) is complete.** `web/dashboard` must be a React 19 + Vite app with an entry point, pages, the shell and the `components/kana` primitives, and `npm run check` and `npm run build` must pass. If it is incomplete, **finish it first**, to that prompt's requirements, before any backend work.
2. **Baseline.** Record the results of `git status`, `make lint`, `make test` and `make build` before you change anything.
3. **Branch.** Work on a branch named `phase1-management`. Commit at the end of each milestone with a descriptive message. Do not push, and do not merge.

## 1. Decisions already made (do not reopen)

| Topic | Decision |
| --- | --- |
| Transport | The owner's Tailscale tailnet. No Spudshell tunnel in Phase 1 |
| Binaries | `spudshell` (CLI), `spudshell-agent`, `spudshell-helper`. Go 1.25, built with `CGO_ENABLED=0` for `linux/amd64`, `linux/arm64`, `darwin/amd64` and `darwin/arm64` |
| Storage | SQLite per device through a pure-Go driver (for example `modernc.org/sqlite`), WAL mode, with versioned migrations embedded in the binary. **PostgreSQL is removed** from the Phase 1 build, dev flow, `compose.yaml` and docs. Git history keeps it |
| Phase 2 code | `internal/network`, `internal/coordination`, `cmd/control` and the WireGuard sync loop are excluded from Phase 1 binaries (build tags, or moved under `phase2/`). They must still compile in CI |
| Port | `7443/tcp`, which serves the UI and `/peer/v1` |
| Browser TLS | `tailscale cert` for the `*.ts.net` name, with a self-signed fallback and a UI warning. The certificate renews automatically before expiry |
| Agent-to-agent | mTLS with self-signed device certificates derived from each device's Ed25519 key, pinned at pairing |
| Pairing | An 8-group code with at least 40 bits of entropy, single use, valid for 15 minutes, with at most 5 failed attempts per code. Proof is an HMAC challenge–response over TLS, so the code is never sent in clear. Fingerprints are compared on both sides |
| Passwords | Argon2id (`golang.org/x/crypto/argon2`) |
| TOTP | RFC 6238, SHA-1, 6 digits, 30-second step, ±1 step window, and a code cannot be reused within its window. Use a maintained library such as `github.com/pquerna/otp` |
| Fleet-state versions | Lamport counter with device-ID tie-break. The losing value is written to the audit log. This resolves SRS OI-3 |
| Log sources (SRS OI-1) | All four LOG-001 sources: systemd journal, configured application log files, Docker container logs (through the helper), and Spudshell agent, security and audit logs |
| Docker | The helper talks to the Docker Engine API over the Unix socket, allowing only GET requests on list, inspect, stats, events and logs paths. The agent never has socket access |
| Email | Resend HTTPS API called directly (no SDK). The notifier is behind a `Notifier` interface |
| Release signing | minisign (Ed25519). The private key is offline and never in CI. Agents embed the public key(s) |
| Installer verification (SRS OI-2) | The installer pins the SHA-256 of a small static `spudshell-verify` binary that is published with each release. The installer downloads it, checks the pinned hash, then uses it to verify `manifest.json.minisig` before executing anything else. `minisign`, if already installed, is an accepted alternative. Checksum-only installation requires `--insecure-checksum-only` and prints a warning |
| Tailscale status | Read with `tailscale status --json` and `tailscale ip`, with a bounded timeout. No Tailscale Go module dependency |
| Charts | uPlot, styled with the design tokens |

Record the OI-1, OI-2 and OI-3 resolutions in SRS §12 by marking them *Resolved*, with a date and a one-line decision each.

## 2. Definition of done

Every item below must be **demonstrated**, with the commands and output (or screenshots) given in the handoff. Items marked ★ also need an automated test.

### Install and identity
1. ★ The one-command installer runs on Linux (amd64; arm64 tested in a VM or emulator) and macOS packaging is produced.
   - The installer verifies the signed manifest and creates the service account.
   - It installs the agent and helper under systemd or launchd.
   - Rerunning it preserves state.
   - A tampered artifact, a tampered manifest and an invalid signature are each refused.
2. ★ `spudshell init` creates the fleet, password, TOTP (QR code in the terminal plus the secret) and 10 recovery codes, and optionally the Resend settings.
3. ★ Pairing works: code generation in the UI and CLI, `spudshell join`, and propagation to every device. Expired, reused and brute-forced codes are refused. Renaming and removing devices propagate, and a removed key is rejected.

### Access and UI
4. ★ Login with password and TOTP, and with a recovery code. Rate limiting works. Changing credentials invalidates sessions on every device. `spudshell auth reset` works and is audited.
5. ★ The agent listens only on Tailscale addresses. It is unreachable on loopback (outside dev mode), on LAN and on public addresses.
6. ★ Hub proxying works. Logged in on device A, the switcher shows every device, and each device page shows **that device's** real data. Requests from unpaired keys are rejected. Peer-version skew is shown when it occurs.
7. Every page in `docs/ui-design.md` §4 works with real data at 360px, 768px and 1280px wide, with screenshots. **`src/fixtures/` is deleted, and no `DummyBanner` or `DummyZone` usage remains.** Check with `grep`.
8. Every state is shown as specified in `ui-design.md` §5 (online, stale, offline, unreachable from this hub, collection off, unsupported, maintenance). Demonstrate each by stopping agents, cutting connectivity and disabling sources.

### Data
9. ★ The collectors work on Linux:
   - metrics (CPU, memory, every filesystem, uptime, load, temperatures);
   - all four log sources, with filters and search;
   - read-only Docker (containers, health, restarts, CPU and memory);
   - watched systemd units;
   - HTTP and TCP checks;
   - OS status (apt and dnf pending updates, security count, reboot-required);
   - Tailscale path;
   - uptime history.

   On macOS, metrics and Tailscale status work and the rest is labelled unsupported. Nothing is ever reported as zero when it is missing.
10. ★ Each source has its own opt-in, which defaults to off. Disabling a source offers keep or delete. Retention defaults to 7 days and can be changed. The setup-time storage estimate is shown. The quota is enforced, deleting oldest data first, and the audit log is protected from that expiry.
11. ★ Dashboards: widget layouts are stored on the device and look the same from any hub. The fleet layout can be exported and imported. Reset to default works. The widget catalog matches WID-002.
12. Service links, diagnostics and the full audit log are real.

### Alerts
13. ★ Every alert rule in ALR-002 works, with thresholds, durations and per-device overrides.
14. Real emails are delivered through Resend, given a key the owner provides at run time:
    - a disk-threshold alert;
    - a failing check;
    - a device powered off, which produces **exactly one** offline email;
    - the "resolved" emails that follow.

    Quiet-hours digest, mutes, maintenance suppression, the daily cap, retry with backoff and "send test alert" all work.

    ★ Automated tests use a fake notifier. Without a key, demonstrate with the development notifier and list the real-email check as an owner-only step.

### Updates and reboot
15. ★ A local release server (a fixture signed with a **test key**) serves releases. The fleet auto-updates in its window: canary first, soak, then the rest. "Check now" and "update all" work from the UI and CLI, as do pin, skip, channel choice and history.
16. ★ A deliberately broken release fails its health gate on the canary and rolls back automatically. The rollout halts and an alert is raised. Downgrades, unsigned releases, wrongly signed releases and expired manifests are each refused.
17. ★ Reboot runs through the helper. It requires typing the device name to confirm, is audited, suppresses alerts while it runs, and the device reports back afterwards. **Test it only on a disposable VM or container, or with the helper in dry-run mode. Never reboot the development machine.**
18. ★ The helper rejects unknown operations and parameters, and any Docker mutation. The agent runs without root and without access to the Docker socket.

### Release and lifecycle
19. CI workflows exist: checks, tests, `govulncheck`, `npm audit`, reproducible cross-builds, provenance attestations, and draft releases. Actions are pinned to SHAs. The release flow in `docs/release-process.md` has been rehearsed end to end with a **test key**.
20. ★ `spudshell uninstall` removes everything, with the keep/delete-data choice, and notifies peers.
21. `spudshell status` and `spudshell doctor` diagnose the common failures (Tailscale down, missing certificate, port in use, peer unreachable, quota near full, alert delivery failing).

## 3. Milestones

Work in this order. **Each milestone ends with tests passing, the app building, the UI working against the real backend for that milestone's features, the relevant fixtures deleted, and a commit.**

| # | Milestone | Ends when |
| --- | --- | --- |
| M0 | **Baseline and cleanup.** Branch; exclude Phase 2 from the build; remove PostgreSQL, `compose.yaml` and DB make targets from the Phase 1 path; set up the new binary layout | `make lint test build` passes with no PostgreSQL |
| M1 | **Agent core.** State directory, SQLite and migrations, Tailscale-only listener, TLS and certificate renewal, embedded UI via `go:embed`, structured logging with redaction, systemd and launchd units | The browser loads the embedded UI from `https://<host>.ts.net:7443` |
| M2 | **Authentication.** `init`, sessions, CSRF, rate limiting, recovery codes, `auth reset`. The UI's `lib/auth.ts` turns gating on | Definition-of-done item 4 |
| M3 | **Fleet.** Pairing, peer records, fleet-state replication, heartbeats, `/peer/v1`, hub proxy and fan-out, version skew. The UI switcher and fleet overview use real data | Items 3, 5, 6 and 8 (connectivity states) |
| M4 | **Collectors, opt-in, retention and quota.** Port and extend `internal/management` | Items 9, 10 and 12 |
| M5 | **Dashboards.** Layout storage on the device, export and import, the full widget catalog | Item 11 |
| M6 | **Alerts** | Items 13 and 14 |
| M7 | **Helper.** Reboot, the Docker filter, privileged reads | Items 17 and 18 |
| M8 | **Updates and supply chain.** Manifest, verification, staging, health gate, rollback, rollout, UI and CLI; `spudshell-verify`; installer; uninstall; CI workflows | Items 1, 15, 16, 19 and 20 |
| M9 | **Hardening and acceptance.** `doctor`, a review against SRS §7, all docs updated, a full run against the definition of done | Every item, with evidence |

Develop and test the multi-device behaviour (pairing, proxy, replication, offline alerts, rollout) with **several agents on one machine**, as described in `docs/development.md`. Also test on every real device you can reach. Do not claim a hardware result you did not observe.

## 4. Rules

- **API contract.** The UI's `src/lib/api.ts` is the contract.
  - When a backend feature lands, replace that fixture function with the real call, delete its fixture file, and remove the dummy banner in the same commit.
  - Change the TypeScript types only together with the Go handlers, and keep them in sync. Generating them from Go types, or a shared schema test, is encouraged.
- **Security.**
  - Follow SRS §7 and `docs/security-model.md`.
  - Secrets never go in logs, URLs, command-line arguments, exports or alert emails. Every privileged path goes through the helper's typed allowlist.
  - Run `govulncheck` and `npm audit` and resolve what they find.
- **UI.**
  - Every new or changed screen follows `docs/ui-design.md`: tokens only, the shared primitives, the status mapping, and the mobile rules. No external asset requests.
  - Before writing new UI code, read the relevant section of the design doc.
- **Robustness.**
  - Every network call is bounded by timeouts and cancellable, with jittered backoff.
  - All untrusted input is validated, with message-size limits.
  - State files are written atomically. Corrupt telemetry is discarded and audited; corrupt identity is **never** silently regenerated.
- **Resources (REL-003).**
  - Measure the agent's CPU and memory at steady state with all sources enabled, and report the numbers.
  - Target under 5% of one core and under 150 MB RSS on Raspberry Pi-class hardware. Use a constrained container or VM if no Pi is available, and say which.
- **Tests.**
  - Unit tests run unprivileged.
  - Tests needing root, systemd, Docker or VMs are labelled and run with one documented command (for example `make test-integration`).
  - CI must not report a skipped integration suite as passing.
- **Hygiene.**
  - Never commit secrets, real tailnet names, real IPs, real email addresses, Resend keys, signing keys (test keys may be committed only if they are clearly named as test keys and rejected by release builds), or machine state.
  - `git diff --check` must pass.

## 5. Owner-only steps (prepare, don't fake)

Prepare everything needed for these steps, write exact instructions in the handoff, and do not simulate them as if they were done:
1. Enable HTTPS certificates and MagicDNS in the tailnet admin console. Set key expiry for unattended devices.
2. Generate the **production** minisign key offline. Put its public key in `keys/release.pub` and in the build, and sign the first real release.
3. Create a Resend send-only API key and run the real-email checks (item 14).
4. Install on the real fleet: a Raspberry Pi (arm64), at least one more Linux machine and a Mac. Run the platform test matrix (SRS §11.18), and run a staging device on `prerelease` for one release cycle (§11.19).
5. Provide the `SECURITY.md` contact address.

## 6. Documentation

- Update `README.md`, `docs/development.md`, `docs/management-runbook.md`, `docs/networking-runbook.md`, `docs/architecture.md` (replace §9 with the implemented layout) and `docs/ui-design.md` so they describe **what is actually built**.
- Remove every "target / not implemented" banner that is no longer true, and keep any that still are.
- Add `SECURITY.md`, with a placeholder contact clearly marked for the owner to fill in, and `CHANGELOG.md`.

## 7. Handoff report

Finish with:
1. **The definition-of-done table:** each item, its status (done, done with automated test, or owner-only), and its evidence (command and output summary, test name, or screenshot path).
2. **Exact commands run** (formatting, lint, unit, integration and UI checks, cross-builds, release rehearsal, installer tests) and their results, including anything skipped and why.
3. **Measured resource usage.**
4. **The changed-files summary,** the dependencies added (with versions and licences), and the important design decisions.
5. **The owner-only steps,** with exact instructions.
6. **Remaining limitations,** stated honestly.

The task is complete only when the system works end to end: installed from a signed release, used from a phone over Tailscale, showing real data for every device, alerting by email, and updating itself with rollback, supported by evidence and not merely described.

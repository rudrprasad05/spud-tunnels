# Implementation prompt: build the Spudshell networking MVP

You are working in the Spudshell repository. Implement the complete networking MVP described below. Do not stop at a design, scaffold, proof of concept, mocked transport, or a list of suggested changes. Inspect the repository first, preserve unrelated behavior, then implement, test, and document a working vertical slice.

Read `docs/SRS.md` before making changes. It is the source of truth. This task implements only its installation, identity, enrollment, coordination, encrypted networking, naming, revocation, and reliability requirements. Management UI, metrics, logs, Docker monitoring, remote actions, widgets, PostgreSQL-backed management features, multi-user support, Windows, mobile clients, subnet routing, exit nodes, and general LAN broadcast emulation are explicitly out of scope.

## Required outcome

The finished system must let one owner do this:

1. Deploy a small public Spudshell coordination and encrypted relay service on an ordinary public Linux host or AWS VM.
2. Run one installation script on a Fedora machine and initialize a private Spudshell network named `spud` with the device name `fedora`.
3. Generate a short-lived, single-use invitation on the Fedora machine.
4. Run the same installation script on a Debian machine at a different location and join it as `debian` by pasting the invitation when prompted. Do not require putting the invitation in shell history or process arguments.
5. Have both system services start automatically and reconnect after reboot.
6. Resolve the machines as `fedora.spud` and `debian.spud` on their respective hosts.
7. From Fedora, successfully run `ssh user@debian.spud`, subject only to Debian's normal SSH server and user authentication. From either host, reach an HTTP server bound to the other host's Spudshell address with a normal browser or `curl`.
8. Preserve existing peer connectivity during a temporary coordination-service outage whenever the cached peer endpoints and valid keys still permit a direct or previously known relay path.

Fedora and Debian are not on the same physical LAN and may both be behind NAT. “As if on the same LAN” means ordinary unicast IP connectivity over a private Layer 3 overlay. It does not require Ethernet bridging, ARP forwarding, mDNS reflection, multicast, or broadcast discovery.

## Non-negotiable architecture and security constraints

- Use WireGuard or an established WireGuard implementation for the encrypted device-to-device data plane. Do not design new cryptography.
- Prefer direct peer-to-peer UDP paths. Implement endpoint discovery and NAT traversal suitable for common home NATs. When a direct path cannot be established, fall back automatically to the project's public relay.
- Relayed packets must remain end-to-end encrypted between devices. The relay must never receive device private keys or plaintext tunneled traffic.
- The public service is a coordination, rendezvous, and relay service—not a VPN concentrator and not a management server. Normal traffic must not be routed through it when a direct path works.
- Every installation must generate an immutable random device UUID and a local device keypair. Private keys must never leave the device and must be stored root-only.
- The owner must have a cryptographic signing identity. Enrollment, membership, device names, key changes, and revocations must be owner-authorized and independently verifiable by devices. Do not treat control-service database contents as sufficient authorization.
- Invitations must be single-use, short-lived, replay-resistant, scoped to one network, and safe to paste into a secret interactive prompt. Never log an invitation or place it in a command line, URL query, systemd unit, or world-readable file.
- Use TLS with certificate validation for all public coordination connections. Refuse insecure defaults. Development-only insecure modes, if unavoidable, must require an explicit flag and must not be used by installation documentation.
- A peer must authenticate another peer cryptographically. Knowledge of a private IP or device name is not identity.
- Cache signed network state and peer configuration locally so a coordination outage does not tear down valid established tunnels. Clearly document which operations cannot work during an outage.
- Revocation must propagate promptly to reachable peers and must be enforced after receipt even if the revoked device knows old endpoints. Document the unavoidable limitation for offline peers that have not yet received a revocation.
- Do not disable SELinux, firewalld, nftables, NetworkManager, systemd-resolved, or the host firewall. Integrate narrowly and restore host configuration during uninstall.
- Do not require opening SSH or HTTP to the public internet. Services bound to the Spudshell interface/address must be reachable through the overlay like any other unicast IP service.
- Do not silently run the entire application as unrestricted root. Isolate the minimum Linux networking operations and document every required capability. Files containing private material must use restrictive ownership and permissions.

## Components to implement

### 1. Linux device daemon

Extend or replace the current placeholder agent with a production-shaped daemon that:

- persists the device UUID, keys, signed membership state, stable overlay addresses, peer endpoints, and last valid configuration;
- creates and maintains a private tunnel interface with deterministic, collision-safe addressing;
- establishes direct WireGuard sessions, performs authenticated heartbeats, detects stale peers, and switches to the relay when necessary;
- survives process restarts, network-interface changes, DHCP changes, suspend/resume where the platform exposes it, and host reboot;
- never deletes or replaces unrelated host routes, DNS settings, or firewall rules;
- uses bounded retries with jittered backoff and useful structured logs without secrets;
- reports peer name, overlay address, online/stale state, and direct/relayed/unknown path through the CLI;
- continues using the last valid signed state when coordination is temporarily unavailable.

Use a stable private IPv4 range and, if helpful, a generated IPv6 ULA prefix. Detect conflicts with host routes and other Spudshell networks rather than blindly installing an overlapping route. Address assignment must be stable across restart and must not use editable device names as identity.

### 2. Coordination and relay service

Create a separately runnable public service that:

- accepts authenticated device presence and endpoint updates;
- distributes only owner-authorized membership, names, keys, revocations, and peer endpoint data;
- assists UDP NAT traversal;
- relays already encrypted packets when direct connectivity is not possible;
- prevents arbitrary unauthenticated relay use and applies conservative connection, bandwidth, message-size, and rate limits;
- persists only the minimum coordination state needed for enrollment and reconnects;
- exposes liveness and readiness checks that reveal no network membership or secrets;
- supports graceful restart and schema/state migration if it has persistent storage;
- can be deployed as a container with a pinned, non-root image and as a documented systemd service or equivalent;
- includes an example reverse-proxy/TLS deployment and a minimal AWS/Linux-host deployment guide without embedding cloud credentials.

Keep coordination and relay concerns modular even if the MVP ships them in one binary or process. A relay outage must not affect direct peer traffic.

### 3. Owner, enrollment, and network lifecycle CLI

Evolve the existing `spudshell` CLI into a coherent interface. Exact subcommand names may improve on the examples, but the documented workflow must cover:

```text
spudshell network init --name spud --device-name fedora --control https://control.example.com
spudshell invite create --expires 10m
spudshell join --device-name debian --control https://control.example.com
spudshell status
spudshell peers
spudshell device rename debian debian-lab
spudshell device revoke <device-id>
spudshell doctor
```

`join` must read the invitation from a TTY without echo, or from a root-readable file/stdin through an explicitly documented safe path. Commands must return meaningful exit codes and actionable errors. `status` and `doctor` must distinguish DNS failure, coordination failure, direct-path failure, relay use, stale state, missing privileges, and host configuration conflicts.

The first device must create the owner identity and network state locally. Backing up and restoring the owner identity must be documented, but do not invent a hosted account or password-recovery service. Destructive identity replacement must require explicit confirmation and must never happen during an ordinary reinstall.

### 4. Private naming and DNS

Implement editable, propagated peer names under the private `.spud` suffix:

- `fedora.spud` and `debian.spud` must resolve only on enrolled devices;
- names must be normalized, validated, unique, and owner-authorized;
- renaming must not change device UUID, keys, or overlay addresses;
- name updates and revocations must propagate and survive reboot;
- DNS must return only valid, non-revoked peer mappings;
- integration must work on current Fedora and Debian without replacing the user's global resolver configuration;
- use split DNS through NetworkManager/systemd-resolved when available, with a documented safe fallback when it is not;
- installation and uninstall must be idempotent and must restore only settings Spudshell created.

Do not rely on editing `/etc/hosts` as the primary implementation. It does not provide an adequate propagated, revocation-aware private DNS system.

### 5. One-script installation

Add a release installation script intended to be fetched from GitHub. It must:

- support current Fedora and Debian on `amd64` and `arm64`;
- detect OS, architecture, init system, TUN availability, required kernel features, DNS integration, firewall tooling, and port conflicts;
- download a versioned release artifact and verify a published SHA-256 checksum before installation;
- install the CLI and daemon, restricted directories, configuration, and a hardened systemd unit;
- be safe to rerun and upgrade without overwriting identity or valid local state;
- interactively offer “create a network” or “join a network” and prompt secretly for an invitation when joining;
- clearly show the proposed device name, `.spud` name, control URL, and local changes before applying them;
- start the service, wait for readiness, and run a useful post-install connectivity/DNS diagnostic;
- fail safely with remediation instructions and no half-written configuration;
- include an uninstall path that preserves identity by default and requires separate confirmation to remove it;
- never use `curl | sh` as an excuse to skip checksum verification, input validation, quoting, least privilege, or failure handling.

Keep the repository's existing developer setup script separate from the end-user release installer. Name and document them so they cannot be confused.

## Implementation expectations

- Work with the existing Go module and repository layout unless a change is justified. Reuse the current configuration, signal handling, logging, tests, and Make targets where sensible.
- Prefer small, explicit packages for identity, signed state, enrollment, coordination client/server, relay, tunnel management, DNS, platform integration, and CLI presentation.
- Use maintained libraries and pin versions. Record significant protocol and dependency choices in an architecture decision document under `docs/`.
- Define a versioned wire protocol and persisted-state format. Reject unsupported versions cleanly and write migrations for persistent state instead of silently discarding it.
- Use atomic writes and restrictive permissions for device state. Handle corruption without generating a new identity behind the user's back.
- Make all network operations cancellable and bounded by timeouts. Apply message-size limits and validate all untrusted input.
- Keep UI, telemetry, Docker, action execution, and PostgreSQL work out of this change except where an existing build must remain functional.
- Do not claim a behavior is complete if it is mocked, skipped, or only works when both peers share one LAN.
- Do not commit secrets, real public endpoints, private keys, invitations, cloud credentials, generated binaries, or machine-specific state.

## Required automated verification

Add deterministic tests at the appropriate levels. At minimum cover:

1. Device and owner key generation, secure persistence, reload, and corrupt-state handling.
2. Signed membership verification, tamper rejection, network scoping, and unsupported versions.
3. Single-use invitation expiry, replay rejection, logging redaction, and concurrent redemption.
4. Stable address allocation, duplicate-name rejection, rename propagation, and route-conflict handling.
5. Enrollment of a second device and authenticated peer configuration exchange.
6. Direct encrypted peer traffic through isolated Linux network namespaces or equivalent integration infrastructure.
7. Two peers behind separate simulated NATs establishing a direct path where possible.
8. Forced direct-path failure causing automatic encrypted relay fallback, including a check that the relay cannot read tunneled payloads.
9. Coordination shutdown while an existing peer connection and ordinary TCP stream continue.
10. Revocation preventing a revoked peer from reconnecting after the signed revocation reaches the other peer.
11. `.spud` DNS resolution, rename, revocation removal, and resolver restoration.
12. SSH-shaped and HTTP TCP traffic crossing the overlay. Use a disposable test server; do not weaken the host's real SSH configuration.
13. Daemon restart and host-network change recovery without identity or address changes.
14. Installer idempotency, checksum rejection, unsupported-platform failure, upgrade preservation, and uninstall preservation/removal behavior.

Tests requiring root, network namespaces, TUN, or containers must be clearly labeled and runnable through one documented command. Unit tests must remain unprivileged. CI should run everything it safely can and must not silently mark the core overlay integration suite as successful when it was skipped.

## Manual acceptance test

Provide a concise runbook using two real machines on different internet connections and one public coordination/relay host. The final validation must demonstrate:

```text
# Fedora
getent hosts debian.spud
spudshell peers
ping -c 3 debian.spud
ssh user@debian.spud
curl http://debian.spud:<test-port>/

# Debian
getent hosts fedora.spud
spudshell peers
ping -c 3 fedora.spud
curl http://fedora.spud:<test-port>/
```

Also demonstrate a forced relay path, a coordination-service outage with an existing connection, service restart on both peers, a device rename, and device revocation. Record expected output patterns without recording real keys, invitations, IPs, usernames, or domains.

Success means normal IP applications work without Spudshell-specific proxies or per-application configuration. SSH authentication remains ordinary SSH authentication; Spudshell supplies private reachability and device identity but must not weaken or replace `sshd` security.

## Completion and handoff

Before declaring completion:

- run formatting, static checks, unit tests, integration tests, release builds, and installer tests;
- report exact commands and results, including any test that could not run and why;
- update the README and development documentation with the real workflow and troubleshooting steps;
- include the public-service deployment guide and the two-device acceptance runbook;
- list changed files and important design decisions;
- identify remaining limitations honestly, especially NAT types, relay throughput, DNS integration differences, coordination-outage behavior, and unsupported Linux environments;
- ensure `git diff --check` passes and no secret or generated machine state is present.

Do not broaden scope into management features. The task is complete only when the Fedora and Debian workflow is implemented end to end and supported by evidence, not merely described.

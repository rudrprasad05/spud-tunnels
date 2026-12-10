# Spudshell Software Requirements Specification

**Version:** 0.1  
**Status:** MVP baseline  
**Target scale:** One owner and up to 10 devices  
**Primary platforms:** Linux and macOS

## 1. Purpose

This document defines the minimum viable product (MVP) for Spudshell and is the scope boundary for implementation. Spudshell is a self-hosted, encrypted peer-to-peer device network with a private, uniform management interface. It is intended to replace the need to remember device addresses, ports, credentials, and separate monitoring URLs for a small personal fleet.

New features are out of scope unless this document is deliberately revised. Implementation details may change, but they must continue to satisfy the requirements and security boundaries below.

The key words **MUST**, **MUST NOT**, **SHOULD**, and **MAY** are normative.

## 2. Product goals

The MVP MUST:

1. Connect the owner's devices through an end-to-end encrypted private network.
2. Prefer direct peer-to-peer paths and use an encrypted relay only when a direct path cannot be established.
3. Keep established network operation independent of a continuously available coordination service.
4. Give every device a stable, editable name and make devices reachable by name rather than memorized addresses.
5. Present the same private management UI on every supported device.
6. Provide a fleet summary and fast context switching between devices.
7. Allow each device to opt in separately to management data collection.
8. Show unified system metrics and logs without creating a central telemetry store.
9. Provide narrowly allowlisted operational actions without exposing a general remote shell.

## 3. System boundary and architecture

Spudshell has three logical planes:

- **Data plane:** Encrypted device-to-device traffic. Traffic SHOULD be direct. Relayed traffic MUST remain end-to-end encrypted so the relay cannot inspect its contents.
- **Coordination plane:** A small publicly reachable rendezvous and relay service, initially expected to run on AWS. It assists enrollment, endpoint discovery, NAT traversal, and relaying. It MUST NOT be the path for direct traffic or the authoritative executor of device-management actions.
- **Management plane:** APIs and a web UI hosted by Spudshell devices and reachable only from inside the private network. Management data is obtained from the device that owns it.

The system is distributed but not coordination-free. Devices MUST cache sufficient signed network state to preserve existing connectivity across a coordination-service outage. During such an outage, adding devices, immediately reaching previously undiscovered endpoints, or receiving new revocations MAY be unavailable. Normal operation MUST resume without rebuilding the network when coordination returns.

Each device MUST have a globally unique immutable identifier independent of its editable display name, IP address, hostname, and cryptographic keys. Heartbeats and gossip MAY distribute liveness, naming, endpoint, and operational state. Gossip MUST NOT replace cryptographic authorization.

There is no central management database in the MVP. Logs, metrics, action history, and device-specific configuration MUST remain on the device that produced them. Frontend caching is permitted but MUST be treated as non-authoritative and bounded.

## 4. Users and trust model

### 4.1 MVP user model

- The MVP supports exactly one network owner.
- Multi-user accounts, teams, roles, and delegated administration are out of scope.
- Possession of a device alone MUST NOT grant authority to enroll or administer other devices.

### 4.2 Owner authority

- The owner MUST have a cryptographic identity used to authorize enrollment, naming, configuration changes, and revocation.
- Owner-authorized state MUST be signed and independently verifiable by devices.
- Private device keys MUST be generated and retained on their originating device.
- The public coordination service MUST NOT possess sufficient credentials to impersonate the owner or a device.

## 5. Functional requirements

### 5.1 Installation and platforms

**NET-001** The MVP MUST support Linux on `amd64` and `arm64`, including Raspberry Pi hardware capable of running a supported architecture.

**NET-002** Linux delivery MUST use release artifacts and an installation script obtainable from GitHub. The implementation SHOULD avoid distribution-specific dependencies where practical.

**NET-003** The MVP MUST support macOS on Apple Silicon and Intel for private networking and basic system metrics.

**NET-004** Linux MUST receive the complete MVP management feature set. macOS MAY omit Linux-specific sources and privileged actions, including systemd journals and Linux container integrations.

**NET-005** Snap, Homebrew, apt, rpm, other package-manager distribution, Windows, and mobile clients are not MVP deliverables.

### 5.2 Enrollment and membership

**ENR-001** A trusted device MUST be able to generate a single-use, short-lived invitation for a new device.

**ENR-002** Enrollment MUST occur through the CLI and MUST NOT require a public website account.

**ENR-003** Invitations MUST expire, MUST be resistant to replay, and MUST NOT reveal reusable owner credentials.

**ENR-004** A newly enrolled device MUST receive the signed membership and network configuration required to find authorized peers.

**ENR-005** The owner MUST be able to revoke a device. Revocations MUST propagate to reachable peers promptly and to offline peers when they next reconnect.

**ENR-006** A revoked device MUST be rejected even if it still knows prior peer addresses. The SRS acknowledges that a peer which is offline and has not received the revocation cannot enforce it until it reconnects or the relevant cached credentials expire.

### 5.3 Private networking

**NET-101** All device-to-device private network traffic MUST be end-to-end encrypted using an established, reviewed tunneling protocol such as WireGuard.

**NET-102** The MVP network policy is all-to-all among enrolled, non-revoked devices.

**NET-103** Devices MUST attempt direct connectivity across typical NAT and firewall environments.

**NET-104** When direct connectivity fails, devices MUST be able to use the configured relay without exposing plaintext traffic to it.

**NET-105** Existing peers MUST remain able to communicate during a coordination outage while their cached keys and membership state remain valid.

**NET-106** The UI MUST identify whether a peer connection is direct, relayed, offline, or unknown.

**NET-107** Private addresses MUST be stable enough for bookmarks and service configuration. Address conflicts MUST be detected and resolved automatically.

### 5.4 Device naming and discovery

**NAM-001** Every enrolled device MUST have a unique, human-readable network name.

**NAM-002** The owner MUST be able to rename a device from the CLI or private UI.

**NAM-003** Name changes MUST propagate to peers and MUST NOT change the device's immutable identifier.

**NAM-004** Peers MUST be resolvable through a private DNS namespace. The final suffix is an implementation decision; examples in documentation MAY use names such as `pi-home.spud`.

**NAM-005** Duplicate or invalid names MUST be rejected with a clear correction path.

### 5.5 Private management UI

**UI-001** The same management UI and navigation model MUST be served by every Linux or macOS Spudshell installation.

**UI-002** The management UI MUST listen only on the private Spudshell interface by default. It MUST NOT be exposed on a public or ordinary LAN interface by default.

**UI-003** Management sessions and APIs MUST use encrypted, mutually authenticated connections even though they operate inside the private tunnel.

**UI-004** The dashboard MUST summarize every enrolled device, including at least name, operating system, online state, last seen time, connection path, management opt-in state, and available health summary.

**UI-005** The owner MUST be able to switch device context without entering an address, port, or device-specific password.

**UI-006** A network-only device MUST still appear in the fleet view, but its management data MUST be shown as disabled rather than missing or failed.

**UI-007** A UI hosted on one device MUST query the selected peer for authoritative live or historical management data. Temporary frontend caching MAY improve navigation but MUST show data age and stale state.

### 5.6 Management opt-in

**MGT-001** Private networking is mandatory for an enrolled device; management collection is a separate per-device opt-in.

**MGT-002** Management collection MUST default to disabled unless the installer explicitly asks and receives confirmation.

**MGT-003** Opt-in settings SHOULD be granular enough to disable metrics, logs, Docker visibility, or actions independently.

**MGT-004** Disabling a collection source MUST stop new collection and MUST offer a separate choice to retain or delete already stored local data.

### 5.7 Metrics

**MET-001** An opted-in Linux device MUST expose CPU utilization, memory utilization, storage utilization, uptime, load, and available temperature sensors.

**MET-002** An opted-in macOS device MUST expose CPU utilization, memory utilization, storage utilization, and uptime. Temperature data is required only when it can be obtained through a stable, safe interface.

**MET-003** Metrics MUST be stored locally on the producing device and MUST follow the configured retention and storage quota.

**MET-004** The dashboard MUST show both fleet-level summaries and a selected device's current and recent metrics.

**MET-005** Missing or unsupported sensors MUST be labeled unsupported; they MUST NOT be reported as zero.

### 5.8 Logs

**LOG-001** The Linux MVP MUST provide a unified view over:

- system journal or the closest supported system log source;
- configured application log files;
- Docker container logs; and
- Spudshell agent, security, and action audit logs.

**LOG-002** Logs MUST remain on the device that produced or collected them. The system MUST NOT require centralized log ingestion.

**LOG-003** The UI MUST support filtering by device, source, service or container, severity where available, time range, and free-text search.

**LOG-004** Every displayed record MUST retain its timestamp, device, source, and available severity metadata.

**LOG-005** The default retention period MUST be seven days and MUST be configurable per device during and after setup.

**LOG-006** Setup MUST estimate expected storage use from observed or user-provided event volume before confirming retention. The estimate MUST be labeled as an estimate.

**LOG-007** Each device MUST support a configurable storage quota and MUST prefer expiring oldest retained telemetry over exhausting the filesystem.

### 5.9 Docker overview

**DCK-001** Docker integration is monitoring-only in the MVP.

**DCK-002** The UI MUST show Docker daemon availability and a list of containers with name, image, state, health when available, CPU use, and memory use.

**DCK-003** The UI MUST make recent container logs available through the unified log viewer when log collection is enabled.

**DCK-004** The MVP MUST NOT create, delete, start, stop, restart, update, or execute commands inside containers.

**DCK-005** The MVP is not a replacement for Portainer and MUST NOT attempt to reproduce full container-management workflows.

### 5.10 Operational actions and shortcuts

**ACT-001** The MVP MUST NOT expose a general interactive remote shell or arbitrary command prompt in the web UI.

**ACT-002** The UI MAY execute only actions explicitly approved on the target device.

**ACT-003** A custom multi-step action MAY be installed locally as a versioned action definition. It MUST have an immutable identifier or content hash, declared parameters, timeout, privilege level, and human-readable description.

**ACT-004** Editing an installed action MUST create a new approval requirement. The browser MUST NOT be able to alter an approved action's executable content at run time.

**ACT-005** Actions MUST run as an unprivileged service account unless a specific operation requires a narrow privileged helper capability.

**ACT-006** General-purpose privileged shell execution and destructive filesystem commands, including unrestricted `rm`, MUST NOT be available through the helper.

**ACT-007** Reboot MAY be supplied as a built-in privileged action. It MUST require an explicit confirmation naming the target device.

**ACT-008** Each execution MUST record locally: requesting owner identity, target device, action version, sanitized parameters, start and end times, outcome, exit status, and bounded output.

**ACT-009** Action output MUST have size and execution-time limits. Secrets MUST be redacted where identifiable and MUST NOT be accepted as ordinary URL or query parameters.

### 5.11 Extensible widgets

**WID-001** The dashboard architecture SHOULD permit additional widgets and shortcuts without redesigning primary navigation.

**WID-002** The MVP widget set is limited to fleet status, system metrics, logs, Docker overview, and approved actions.

**WID-003** A third-party widget marketplace, remotely downloaded widget code, and arbitrary browser plugins are out of scope.

## 6. Security requirements

**SEC-001** The management UI and API MUST be unreachable from outside the private network under default configuration.

**SEC-002** Every peer and management request MUST be authenticated cryptographically. A private IP address alone MUST NOT be treated as identity.

**SEC-003** Communications MUST provide confidentiality, integrity, and replay resistance.

**SEC-004** Sensitive private keys and enrollment secrets MUST be stored using platform-appropriate restricted storage and MUST never appear in ordinary logs.

**SEC-005** The main agent SHOULD run without root privileges. Privileged behavior MUST be isolated behind a minimal, locally enforced interface.

**SEC-006** The privileged helper MUST reject unknown operations and unapproved parameters by default.

**SEC-007** Network membership, names, and revocations MUST be validated as owner-authorized state. Untrusted gossip MUST NOT overwrite valid signed state.

**SEC-008** Security-relevant changes and management actions MUST be recorded in the target device's local audit log.

**SEC-009** Destructive actions MUST require clear target-specific confirmation. The MVP contains reboot but no general remote deletion facility.

**SEC-010** Dependencies providing cryptography, tunneling, or privilege separation SHOULD be established implementations rather than novel cryptographic designs.

## 7. Reliability and performance requirements

**REL-001** The system MUST support one owner and 10 simultaneously enrolled devices.

**REL-002** Failure of one ordinary device MUST NOT prevent communication between other reachable peers.

**REL-003** Failure of the public coordination service MUST NOT terminate already established valid direct tunnels solely because the service is unavailable.

**REL-004** Devices MUST distinguish offline, unreachable, stale, and management-disabled states where the available evidence permits.

**REL-005** Local telemetry collection MUST use bounded CPU, memory, disk, and file handles and MUST apply backpressure or sampling under load.

**REL-006** The UI SHOULD show current fleet state within ten seconds under normal conditions. It MUST show when cached state is older than the expected heartbeat interval.

**REL-007** Coordination, peer APIs, and the UI MUST tolerate temporary network partitions and reconcile signed state when connectivity returns.

## 8. User experience requirements

1. The normal workflow MUST not require remembering an IP address, port, or per-device password.
2. Device identity and device display name MUST always be visible before an action is confirmed.
3. Direct versus relayed connectivity, stale data, unsupported data, and disabled collection MUST be expressed plainly.
4. The fleet dashboard MUST prioritize exceptions: offline devices, resource pressure, failing containers, and failed actions.
5. Device pages MUST use a consistent layout so switching devices does not require relearning navigation.
6. Setup MUST explain the privacy and storage implications of each management source before opt-in.

## 9. Explicit MVP non-goals

The following are outside the MVP and MUST NOT be added incidentally:

- Multi-user support, RBAC, organizations, or external identity providers.
- Windows, Android, iOS, or other mobile clients.
- Package-manager publication.
- Public exposure of the management UI.
- A fully coordination-free network.
- High-availability coordination clusters or multi-region relay fleets.
- Centralized metrics or log storage.
- General remote shell, SSH replacement, or browser terminal.
- Full Docker or container lifecycle management.
- Subnet routing, exit nodes, internet traffic tunneling, or site-to-site gateways.
- Fine-grained network ACLs beyond enrolled-device all-to-all access.
- Third-party widget execution or a plugin marketplace.
- Kubernetes management.
- Enterprise compliance certification or hostile-environment hardening claims.
- Guaranteed access during arbitrary partitions, expired credentials, or unknown endpoint changes.

## 10. MVP acceptance criteria

The MVP is complete only when all of the following can be demonstrated:

1. Ten supported devices can be enrolled with short-lived invitations and addressed by editable private names.
2. Two devices behind different typical home networks establish an encrypted direct connection when traversal permits and fall back to an encrypted relay otherwise.
3. Existing valid peers continue communicating through a temporary coordination outage.
4. A revoked device is rejected after revocation reaches the tested peers.
5. Opening the private UI on two different devices presents the same fleet and navigation model.
6. The UI is not reachable through the devices' public or ordinary LAN interfaces under default configuration.
7. A management-disabled device appears in the fleet without exposing metrics or logs.
8. An opted-in Linux device displays required system metrics, all applicable log sources, and read-only Docker container status.
9. Default seven-day retention, a changed retention value, disk-use estimation, quota enforcement, and oldest-data expiration are demonstrated.
10. A locally approved custom action and the built-in reboot action can be invoked remotely, audited, timed out, and rejected when altered or unapproved.
11. The web UI cannot run an arbitrary command or mutate Docker resources.
12. Linux `amd64`, Linux `arm64` on Raspberry Pi-class hardware, and macOS complete their defined platform test matrix.

## 11. Scope-change rule

A proposed capability is not part of the MVP merely because the architecture could support it. Adding a capability requires:

1. updating the applicable requirements and non-goals in this document;
2. documenting its security and distributed-systems implications;
3. adding objective acceptance criteria; and
4. explicitly deciding what existing work, schedule, or requirement it displaces.

If a feature is not required by this document, it SHOULD be deferred.

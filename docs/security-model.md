# Security model (Phase 1)

**Source of truth:** [SRS v0.2](SRS.md) §4, §6 and §7. This is the user-facing statement required by SEC-011.

## What Spudshell protects

- **Access:** the management UI and API listen only on the device's Tailscale address by default. They are not on your LAN or the internet (SEC-001).
- **Login:** the UI requires your password plus a TOTP code. Repeated failures are slowed down and logged (AUTH-006).
- **Device-to-device:** agents talk to each other over mutual TLS using keys pinned at pairing. An IP address, including a Tailscale address, is never treated as proof of identity (SEC-002).
- **Least privilege:**
  - The agent runs as an unprivileged user.
  - A separate helper does the few root-level tasks (installing updates, rebooting, read-only Docker access, and the storage map), and it refuses anything else.
  - If you turn on file deletion, anyone who controls your owner login can permanently delete what is inside the folders you put on that device's delete allowlist. The helper refuses everything outside them, and system folders even if listed. Keep the list narrow.
  - There is no remote shell and no way to run arbitrary commands from the UI.
  - Docker cannot be changed through Spudshell (SEC-005 to SEC-007, DCK-004, DCK-005).
- **Updates:** releases must carry a signature from an offline maintainer key. A compromised GitHub account or CI pipeline alone cannot push code to your devices. Downgrades are refused, and broken updates roll back automatically (§6, UPD-005, UPD-007).
- **Privacy:** your metrics, logs and history stay on the device that produced them. Spudshell sends no telemetry to the project. Its only outbound connections are update checks to GitHub and alert emails to Resend (§4.2).

## What you are trusting

- **Every paired device.** Your credential hashes, TOTP secret and Resend key are copied to every paired device, so that you can log in anywhere. **Anyone who fully compromises one paired device can take over management of the whole fleet.** This is an accepted Phase 1 trade-off for a single-owner, small fleet. Only pair machines you control and keep patched.
- **Tailscale:** it provides network reachability and encryption between your devices. If your tailnet is compromised, an attacker can *reach* the agents, but still needs your credentials or a paired device key to use them.
- **Resend:** it sees alert email contents (device names, conditions, values). Alert emails never include log contents, secrets or credentials (ALR-008).
- **GitHub:** it hosts releases. Signature verification protects against tampered releases, but not against the update service being unavailable.
- **Tailscale certificates:** these are issued by a public CA, so your `*.ts.net` device names appear in public Certificate Transparency logs.

## Not in scope

Spudshell Phase 1 does not claim protection against:
- an attacker with root on a paired device;
- a malicious maintainer who holds the release key;
- hostile-environment threats.

It is not a compliance product (SRS §10).

## Reporting vulnerabilities

See `SECURITY.md` in the repository root (SUP-008).

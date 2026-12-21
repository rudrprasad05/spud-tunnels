# Changelog

## v0.5.1 (2026-12-22)

### Added
- **Update all devices** button in Fleet settings → Update policy. Every online device checks for the latest release and installs it now, without waiting out its delay. Each device still runs its own update: the helper verifies the release, health-checks the restarted agent and rolls back on failure. The panel shows each device's outcome (installed, rolled back, failed, up to date or skipped). Nothing is forced: a version that already rolled back on a device is skipped there. The device serving the dashboard updates last.

## v0.5.0 (2026-12-22)

### Added
- Android app (`android/`, Kotlin and Jetpack Compose) for quick fleet management over Tailscale: device status, CPU, memory, disk, hottest temperature and problems at a glance, Wake-on-LAN, shutdown and reboot, firing alerts and recent warnings fetched on demand. Includes a home-screen widget, three Quick Settings tiles (wake or shut down a chosen device) and alert notifications polled about every 15 minutes. See `android/README.md`.
- Phones pair as clients, not peers: the same pairing code plus the owner's password and TOTP code. The phone's ECDSA P-256 key lives in the Android Keystore and authenticates every request over mutual TLS. The phone receives no fleet state (no password hash, TOTP secret or alert settings). A phone stays signed in for 90 days and renews with the password and TOTP code; a password change signs it out. New routes: `/api/v1/clients/pair/begin`, `/pair/finish`, `/renew`, `/me`, and owner-only `GET /api/v1/clients` and `DELETE /api/v1/clients/{id}`.
- Fleet settings has a Phones tab listing paired phones, with Remove. Phone changes spread to every agent immediately instead of at the next 30-second heartbeat, so a removed phone is refused fleet-wide within seconds.
- Device summaries include `temperatureMaxCelsius`, the hottest sensor.

### Changed
- Table rows no longer open on click. Each row's ⋮ menu has View as its first item, so choosing Rename or Change icon can no longer open the device by accident.
- A paired phone may shut down the device it is connected to. Browser sessions still can't shut down the device serving the dashboard.

## v0.4.6 (2026-12-19)

### Fixed
- The root helper leaked memory on every Docker query: `dockerGET` built a new `http.Transport` per request, and each kept its idle socket to dockerd and two goroutines alive forever. With the Docker collector polling every 30 s (ping, list, inspect and stats per container), a host with 14 containers grew the helper to 1.3 GB in 18 hours until the kernel OOM killer stopped it, stalling every service on the host. The helper now keeps one Docker client with a 30 s idle timeout. A regression test checks that 500 queries do not grow the goroutine count.

### Changed
- `spudshell-helper.service` sets `MemoryMax=256M`, so a future leak restarts the helper alone instead of starving the host. Self-update installs the new unit file.

## v0.4.4 (2026-12-16)

### Added
- macOS is a supported platform: `install-release.sh` installs, starts and self-updates Spudshell on macOS (amd64, arm64) as launchd daemons, with its own service account and real device metrics (CPU, memory, disk, network, load) collected through `sysctl`/`vm_stat`/`df`/`top`. CI installs and uninstalls an unsigned build on a real `macos-latest` runner on every run.
- Storage map on the Storage page: a sunburst of what uses the disk, scanned on request. Off by default: turn on "Storage map" in device settings.
- Move files and folders to a trash, restore them or delete them permanently. Off by default: turn on "Allow deleting files", then on the device run `sudo spudshell actions allow-delete <folder>`. Nothing outside those folders can be deleted, and `/` and system folders are always refused.
- End a process from the Processes page (SIGTERM or force kill) through the root helper. Off by default: turn on "Allow ending processes" in device settings. The helper signals through a pidfd after re-checking the process start time, and refuses PID 1, kernel threads, Spudshell and Tailscale. Every request is audited (ACT-006).

### Fixed
- `go build ./...` failed on macOS: `internal/management` (an unused duplicate of `internal/collectors`, kept only for the frozen `phase2/` tree) called `syscall.Uname`, which does not exist on Darwin. Switched to `golang.org/x/sys/unix.Uname`, like `internal/collectors/sysinfo.go` already does.

## v0.4.1 (2026-12-15)

### Changed
- Top bar search button is wider.

## v0.3.0 (2026-12-15)

### Added
- Self-update: agents check for signed releases hourly and install them through the root helper, with signature and checksum verification, a post-restart health gate, automatic rollback and per-device "held back" versions. Owner controls on the Updates page and `spudshell update status|check|apply|rollback`.
- Per-device automatic-update switch and install delay (canary rollout); fleet rollout overview.
- Tag-triggered release workflow (build, sign, attest, publish); CI runs only when started by hand.
- Signed-manifest installer: `curl -fsSL https://github.com/rudrprasad05/spud-tunnels/releases/latest/download/install.sh | sudo bash`.
- Alert email through Resend: fleet-wide encrypted configuration, test email, minimum severity, daily cap, retry with backoff.
- Alerts: `device_offline` (raised by exactly one online device) and `update_failed`.
- `spudshell uninstall [--purge]`; `sudo spudshell init`/`join` now start the agent; `doctor` checks the release server and update state.

### Fixed
- CPU and other temperatures from `/sys/class/hwmon` (coretemp, k10temp, nvme, ...) are now collected; previously only thermal zones were read.
- The helper socket is handed to the service account; the agent could not reach the helper on installed devices.
- macOS builds compile again (portable `uname`).
- The updater keeps running while Tailscale is down.

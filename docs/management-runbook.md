# Management runbook (Phase 1)

**Source of truth:** [SRS v0.2](SRS.md)
**Status:** Linux device management is implemented; this runbook still describes a few steps as the target. Where the code differs today:
- The installer does not yet verify a signed manifest (checksum only) and does not prompt for data sources. `spudshell init --enable metrics,logs` or the device's Settings page turns sources on; everything starts **off**.
- `spudshell init` shows the TOTP QR and recovery codes but does not ask you to type a code back.
- `spudshell update` and `spudshell uninstall` do not exist; the Updates page shows release status and **Install is unavailable**.
- macOS collectors and the launchd units are not implemented.
- Alert email delivery is not built; devices still evaluate and show alerts.
- `make test-integration` (root, systemd, Docker, SMART) is not written.

[architecture.md §9](architecture.md#9-codebase-map-phase-1-implemented) maps the code.
**Previous version:** [archive/v0.1/management-runbook.md](archive/v0.1/management-runbook.md), which covered the PostgreSQL and control-plane portal.

Before starting, complete the tailnet prerequisites in [networking-runbook.md](networking-runbook.md).

## 1. Install

Run the installer on each device. It:
- downloads the release for your OS and architecture;
- verifies the **signed manifest** and the artifact checksums before running anything (PLT-004, SUP-009);
- creates the `spudshell` service account;
- installs the agent and the privileged helper;
- registers them with systemd (Linux) or launchd (macOS).

Rerunning the installer is safe and keeps your identity and data.

The installer asks, for each management source, whether to enable it. It explains what each one collects and how much storage it may use (MGT-002, MGT-005, LOG-006). Everything defaults to **off**.

## 2. Create the fleet (first device only)

```text
sudo spudshell init --device-name nas
```

`init` does the following:
- prompts for the owner password (twice);
- shows a TOTP QR code and secret, then asks for a code to confirm it;
- prints **10 recovery codes once**. Store them offline. They are the only way back in if you lose your authenticator and can't reach a device as root;
- asks for the Resend API key and alert recipient email. You can skip this and set them later in Settings → Alerts.

Open `https://nas.<tailnet>.ts.net:7443` and log in with your password and TOTP code.

## 3. Pair more devices

1. In the UI (Fleet → **Add device**) or with `spudshell pair` on a paired device, generate a pairing code. It is single-use and expires in 15 minutes.
2. On the new device, after installing:

   ```text
   sudo spudshell join nas.<tailnet>.ts.net --device-name pi-home
   ```

   Enter the code when prompted. It is not echoed and never goes in shell history.
3. The new device receives the fleet state (peers, credentials, alert and update settings). It then appears on every device's fleet view within one heartbeat (about 30 seconds).

Rename a device in Device → Settings or with `spudshell device rename pi-home pi-garage`. Remove one with `spudshell device remove <device-id>` or from the UI. Renaming never changes the device ID.

## 4. Daily use

- **Log in on any device.** Use the **device selector** in the left navigation to switch scope. No other addresses or passwords are needed (UI-004).
- **Fleet overview** lists problems first: offline devices, active alerts, full disks, failing containers or services, failed updates and pending reboots.
- **Device pages** all use the same layout:

  | Page | Contents |
  | --- | --- |
  | Dashboard | Widgets |
  | Metrics | |
  | Logs | |
  | Docker | Read-only |
  | Services & checks | |
  | OS status | |
  | Updates | |
  | Links | |
  | Diagnostics | |
  | Settings | |

- **States are shown in plain words:**

  | Label | Meaning |
  | --- | --- |
  | *offline* | Peers have lost the device |
  | *unreachable from this hub* | Online elsewhere, but this hub can't reach it |
  | *stale* | Cached data older than the refresh interval, with its age shown |
  | *disabled* | Collection is off |
  | *unsupported* | Not available on this platform or hardware |

- **On your phone:** open any device's `ts.net` URL with Tailscale connected on the phone. Every page works at phone width (UI-009).

## 5. Dashboards and links

- **Edit a device's dashboard:** Dashboard → **Edit**. You can add, move, resize and configure widgets from the built-in catalog (WID-002). The layout is saved **on that device**, so it looks the same from any hub.
- **Fleet overview layout:** saved on the device you are logged into. Use **Export** and **Import** to copy it to other devices.
- **Reset:** **Reset to default** restores a device's original layout.
- **Service links:** add these on Device → Links, for example `Jellyfin · https · 8096 · /`. They open via the device's Tailscale name.

## 6. Opt-in, retention and storage

- **Collection sources:** Device → Settings → Collection has one switch per source: metrics, logs, Docker, services and checks, OS status, and reboot.
  - Turning a source off stops collection.
  - You then choose whether to keep or delete the data already stored (MGT-004).
- **Log retention:** defaults to **7 days** per device and can be changed.
- **Storage quota:** caps all telemetry on the device. When it is reached, the oldest data is deleted first.
- **Usage:** Diagnostics shows actual usage against the quota.

## 7. Alerts

Alerts are emailed through Resend. Set them up in Settings → Alerts:
- **Recipient and API key:** use a *send-only* Resend key. Without a verified sending domain, Resend only delivers to your own Resend account email. That is fine for alerts to yourself (SRS OI-4).
- **Rules:** each rule can be switched on or off and has a threshold and duration. Set fleet defaults, then override per device if needed.
- **Quiet hours:** non-critical alerts are held and sent as one digest afterwards.
- **Mute:** silence one device or the whole fleet for a set time.
- **Send test alert:** sends a test email immediately. Use it after setup and before you travel.

You'll receive one email when a problem starts, one when it clears, and an optional daily reminder while it continues. If a device dies, exactly one of its peers emails you (ALR-003). Alerts are automatically silenced while a device updates or reboots, unless it fails to come back.

## 8. Updates

Spudshell updates itself. Normally you don't need to do anything.
- **Defaults:**
  - auto-update **on**;
  - `stable` channel;
  - window 03:00–05:00 device local time;
  - one canary device first, then everyone else after a 1-hour soak.
- **Updates page:** shows, per device, the installed and available versions, the last check and the update history. It has these controls:
  - **Check now**, for one device or the whole fleet;
  - **Update all**;
  - turn auto-update off for a device or the whole fleet;
  - pin a device to its current version;
  - skip a version;
  - choose a channel.
- **Failed updates:** if an update fails its health check, that device rolls back automatically, the rollout stops and you get an email. Nothing else updates until you act.
- **Refused releases:** unsigned, wrongly signed or older releases are rejected and logged.

CLI equivalents:

```text
spudshell update check | status | apply | rollback | pin | unpin | skip <version>
```

## 9. Reboot

Device → Actions → **Reboot** (only if reboot is enabled for that device).
1. The confirmation shows the device name and ID, and asks you to type the name.
2. Alerts are silenced while the device restarts.
3. The fleet view shows the device going offline and coming back.
4. If it doesn't return within the expected time, you get an offline alert.

## 10. Before you travel

1. Send a test alert from Settings → Alerts and confirm it arrives.
2. Confirm every device shows **online** and **direct or relayed** on the fleet view.
3. Log in from your phone over Tailscale.
4. Check the Updates page: no device stuck in a failed state, and auto-update set the way you want.
5. Confirm you can reach at least one device through **break-glass** access (Tailscale SSH or regular SSH) in case the agent itself fails (DIAG-005).
6. Make sure your recovery codes are stored somewhere you can get to.

## 11. Recovery

- **Lost authenticator:** log in with a recovery code, then re-enroll TOTP under Settings → Security. This signs you out on every device.
- **Lost password and recovery codes:** on any device, as root, run `sudo spudshell auth reset`. The reset is audited and propagates to the rest of the fleet.
- **Agent down:** use break-glass SSH, then `sudo spudshell doctor` and `journalctl -u spudshell-agent`.
- **Bad update not caught automatically:** `sudo spudshell update rollback`.

## 12. Uninstall

```text
sudo spudshell uninstall
```

This removes the agent, helper, services and service account. It asks separately whether to keep or delete local data and keys. Reachable peers are told to remove the device. If none are reachable, remove it from another device's fleet view later (PLT-008).

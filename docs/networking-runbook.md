# Networking runbook (Phase 1: Tailscale)

**Source of truth:** [SRS v0.2](SRS.md) §1.1, §5.4, §5.11
**Previous version:** [archive/v0.1/networking-runbook.md](archive/v0.1/networking-runbook.md), which covered Spudshell's own WireGuard network. That is now deferred to Phase 2.

In Phase 1, Spudshell does **not** create a network. It runs on top of a Tailscale tailnet that you operate yourself. This runbook covers what the tailnet must provide and how to check it.

## 1. Tailnet prerequisites

Do these once, in the Tailscale admin console and on each device.

1. **Install Tailscale on every device** that will run Spudshell, plus the phone or laptop you browse from. Log them all into the same tailnet.
2. **Enable MagicDNS.** Spudshell stores peer addresses as MagicDNS names (for example `pi-home.<tailnet>.ts.net`) where possible, falling back to `100.x.y.z` IPs.
3. **Enable HTTPS certificates** (Admin console → DNS → HTTPS Certificates). This lets each agent get a browser-trusted certificate for its `*.ts.net` name, so your phone shows no warnings (UI-003).
   - Certificate names appear in public Certificate Transparency logs, which reveals your device and tailnet names. Choose device names accordingly.
4. **Let the agent request certificates without root.** On Linux, either set the service account as operator (`sudo tailscale set --operator=spudshell`), or let the installer configure the helper to fetch certificates. The installer reports which method it used.
5. **Key expiry:** for unattended devices you'll rely on while away, consider disabling key expiry for those machines in the admin console, so they don't silently drop off the tailnet. This is a trade-off; see Tailscale's documentation.
6. **ACLs (optional):** if you use Tailscale ACLs, allow every Spudshell device to reach every other on the agent port (default `tcp/7443`), and allow your browsing devices to reach them on the same port.

## 2. What Spudshell binds to

- By default the agent listens **only on the device's Tailscale addresses** (UI-002). It is not reachable on the LAN or public internet.
- If Tailscale is down at agent start, the agent waits and retries, and keeps serving nothing until the interface appears. It never falls back to `0.0.0.0`.
- Changing the listen address (`spudshell config set listen ...`) is possible but shows a persistent warning in the UI.

## 3. Verification

On each device:

```bash
tailscale status                      # device is logged in, peers listed
tailscale ip -4                       # the address the agent will bind to
spudshell status                      # agent up, bound address(es), cert status, peers
spudshell doctor                      # checks tailnet, MagicDNS, cert, port, peers
```

From another tailnet device (browser or curl):

```bash
curl -sI https://<device>.<tailnet>.ts.net:7443/   # expect 200/302, valid cert
```

From a machine that is **not** on the tailnet, or from the device's LAN IP, the port must be unreachable. This is acceptance criterion 5:

```bash
curl -m 5 https://<lan-ip>:7443/       # expect connection refused/timeout
```

## 4. Connection path

The UI shows, for each device, the Tailscale path from the hub: **direct**, **relayed (DERP)** or **offline** (OSS-001). This is read from the local Tailscale daemon. A relayed path still works, but it is slower; long-lived relayed paths usually mean a restrictive NAT on one side.

## 5. Troubleshooting

| Symptom | Likely cause |
| --- | --- |
| Agent not listening | Tailscale down or logged out; `tailscale up` |
| Browser certificate warning | HTTPS certs not enabled for the tailnet, or the agent lacks permission to fetch them; check `spudshell doctor` |
| Peer shows *unreachable from this hub* but online elsewhere | Path between those two devices is broken; check `tailscale ping <peer>` |
| Device vanished from tailnet after months | Tailscale key expiry (§1.5) |
| Peer address stale after rename in Tailscale | Edit the peer's address in Spudshell (PEER-007) |

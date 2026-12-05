# Spud management portal

The management portal is a separate layer from the networking data plane. The
network agent continues to own WireGuard/TUN setup, routes, peer connectivity,
and network heartbeat. The management collector runs alongside it and reports
current Linux system telemetry to the control plane.

## Run locally

Initialize/enroll a device as documented in `docs/networking-runbook.md`, then
start PostgreSQL, apply the telemetry migration, then start the control plane,
API, agent, and Vite application:

```text
make db-up
make migrate-up
make dev-control
make dev-api
make dev-agent
cd web/dashboard && npm run dev
```

Open `/management/devices`. The device list is built from signed enrolled
membership. Online state comes from heartbeat `last_seen`; a local runtime
state can refine it to online, provisioning, or error. Previously reported
telemetry remains visible and is marked stale when the last heartbeat is old.

The API exposes:

```text
GET  /api/v1/devices
GET  /api/v1/devices/:deviceId
GET  /api/v1/devices/:deviceId/metrics
GET  /api/v1/devices/:deviceId/metrics/history?range=1h|6h|24h|7d|30d
GET  /api/v1/devices/:deviceId/logs?source=agent&limit=200&search=warn
POST /api/v1/devices/:deviceId/actions/reboot
```

Set `SPUDSHELL_MANAGEMENT_TOKEN` in a non-local deployment. Management routes
then require `Authorization: Bearer <token>`. The reboot body is exactly
`{"action":"reboot"}`; arbitrary commands and shell requests are rejected.

The owner API signs reboot requests with the owner identity. The control plane
queues the typed request, the target agent receives it on its authenticated
heartbeat, verifies the owner signature again, and executes only the internal
reboot implementation. A reboot is reported as sent/acknowledged before the
agent disconnects; the UI expects the device to transition offline and later
online.

## Linux validation

Compare the portal's current values with:

```bash
uptime
free -h
df -h
cat /proc/cpuinfo
cat /proc/meminfo
ip addr
cat /sys/class/thermal/thermal_zone*/temp
```

Temperature and fan sensors are optional. The collector reports unavailable
telemetry rather than zero and never fails the whole device page because a
machine has no fan or thermal sensor. Storage excludes common pseudo-filesystems.

The agent sends a signed heartbeat every 15 seconds. The control plane writes
the latest payload to `device_latest_telemetry` and one historical sample at
the configured `TELEMETRY_SAMPLE_INTERVAL` (30 seconds by default) to
`device_metric_samples`. Samples older than `TELEMETRY_RETENTION_DAYS` (30 by
default) are removed for that device. The history endpoint downsamples using
30-second, 1-minute, 5-minute, 30-minute, or 2-hour buckets for the supported
ranges.

System and agent logs use fixed, bounded `journalctl` queries when available,
with safe file fallbacks for local development. The browser never executes OS
commands.

Deferred: shutdown/service/package/Docker actions, remote terminal,
SMART/GPU/firewall management, and non-Linux collectors.

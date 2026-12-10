/**
 * The only module that talks to the Spudshell agent (or to fixtures).
 * Pages and hooks import from here; when a backend endpoint for a fixture-backed
 * feature ships, only the function in this file changes.
 */
import alertsFixture from "@/fixtures/alerts.json";
import dockerFixture from "@/fixtures/docker.json";
import fleetSettingsFixture from "@/fixtures/fleet-settings.json";
import linksFixture from "@/fixtures/links.json";
import osStatusFixture from "@/fixtures/os-status.json";
import servicesFixture from "@/fixtures/services.json";
import updatesFixture from "@/fixtures/updates.json";

// ---- Types carried over from the previous dashboard (real API) ----
export type SystemInfo = {
  application: string;
  version: string;
  build_commit: string;
  build_time: string;
  environment: string;
};
export type Readiness = { status: string; database: string };
export type NetworkStatus = {
  network: string;
  device: string;
  device_id: string;
  overlay: string;
  control: string;
  revision: number;
};
export type Peer = {
  ID: string;
  Name: string;
  Overlay: string;
  State: string;
  Path: string;
  Revoked: boolean;
};
export type NetworkPeers = { peers: Peer[]; cached_revision: number };
export type DeviceStatus = "enrolled" | "provisioning" | "online" | "degraded" | "offline" | "error";
export type CpuMetrics = {
  model: string | null;
  architecture: string;
  physicalCores: number | null;
  logicalCores: number;
  usagePercent: number | null;
  currentFrequencyMHz: number | null;
  minFrequencyMHz: number | null;
  maxFrequencyMHz: number | null;
  perCoreUsagePercent?: number[];
};
export type MemoryMetrics = {
  totalBytes: number;
  usedBytes: number;
  availableBytes: number;
  usagePercent: number;
  swapTotalBytes?: number;
  swapUsedBytes?: number;
};
export type StorageVolume = {
  device: string | null;
  mountPoint: string;
  filesystem: string | null;
  totalBytes: number;
  usedBytes: number;
  availableBytes: number;
  usagePercent: number;
};
export type TemperatureSensor = { name: string; valueCelsius: number };
export type FanSensor = { name: string; rpm: number };
export type NetworkInterface = {
  name: string;
  state: string;
  mac?: string;
  addresses: string[];
  receivedBytes: number;
  transmittedBytes: number;
};
export type DeviceTelemetry = {
  collectedAt: string;
  cpu: CpuMetrics;
  memory: MemoryMetrics;
  storage: StorageVolume[];
  temperatures?: TemperatureSensor[];
  fans?: FanSensor[];
  uptimeSeconds: number;
  bootTime?: string;
  hostname: string;
  os: string;
  osVersion: string;
  kernel: string;
  architecture: string;
  agentVersion: string;
  overlayIp?: string;
  lanIps: string[];
  network: NetworkInterface[];
};
export type ManagedDevice = {
  id: string;
  name: string;
  hostname: string;
  status: DeviceStatus;
  os: string | null;
  osVersion: string | null;
  architecture: string | null;
  kernel: string | null;
  agentVersion: string | null;
  overlayIp: string | null;
  lanIps: string[];
  uptimeSeconds: number | null;
  lastSeenAt: string | null;
  cpuUsagePercent: number | null;
  memoryUsagePercent: number | null;
  storageUsagePercent: number | null;
  metrics?: DeviceTelemetry;
  stale: boolean;
};
export type LogEntry = { timestamp: string; level?: string; source: string; message: string };
export type MetricPoint = {
  timestamp: string;
  cpuUsagePercent: number | null;
  cpuFrequencyMHz: number | null;
  memoryUsedBytes: number | null;
  memoryAvailableBytes: number | null;
  memoryUsagePercent: number | null;
  storageUsedBytes: number | null;
  storageAvailableBytes: number | null;
  storageUsagePercent: number | null;
  cpuTemperatureCelsius: number | null;
  fanRpm: number | null;
};
export type MetricHistory = {
  range: string;
  from: string;
  to: string;
  resolution: string;
  points: MetricPoint[];
};
export type MetricRange = "1h" | "6h" | "24h" | "7d" | "30d";
export const METRIC_RANGES: MetricRange[] = ["1h", "6h", "24h", "7d", "30d"];

// ---- Types for features the backend does not provide yet (fixture-backed) ----
export type Severity = "info" | "warning" | "critical";
export type AlertItem = {
  id: string;
  deviceName: string;
  rule: string;
  severity: Severity;
  since: string;
  muted: boolean;
  message: string;
};
export type AlertRule = {
  id: string;
  name: string;
  description: string;
  enabled: boolean;
  severity: Severity;
};
export type DockerContainer = {
  id: string;
  name: string;
  image: string;
  state: "running" | "exited" | "restarting" | "unhealthy";
  status: string;
  cpuPercent: number;
  memoryBytes: number;
  ports: string[];
  restartCount: number;
};
export type ServiceUnit = {
  id: string;
  name: string;
  kind: "systemd" | "check";
  state: "active" | "failed" | "inactive" | "passing" | "failing";
  detail: string;
  lastChecked: string;
};
export type UpdateItem = {
  id: string;
  name: string;
  current: string;
  available: string;
  kind: "agent" | "package";
  status: "pending" | "failed" | "ok";
  rebootRequired: boolean;
};
export type ServiceLink = { id: string; label: string; scheme: "http" | "https"; port: number; path: string };
export type OsStatus = {
  pendingUpdates: number;
  rebootRequired: boolean;
  lastBoot: string;
  timezone: string;
  ntpSynced: boolean;
  securityUpdates: number;
  users: number;
};
export type FleetSettings = {
  alertRules: AlertRule[];
  security: { totpEnabled: boolean; sessionHours: number; recoveryCodesLeft: number };
  updatePolicy: { channel: "stable" | "beta"; autoUpdate: boolean; window: string; rolloutOrder: string };
};
export type FleetUpdateRow = {
  deviceName: string;
  current: string;
  target: string;
  state: "up-to-date" | "pending" | "failed" | "rebooting";
  lastChecked: string;
};

// ---- Errors and request helper ----
export class ApiError extends Error {
  readonly status: number | null;
  readonly unreachable: boolean;
  constructor(message: string, status: number | null, unreachable = false) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.unreachable = unreachable;
  }
}

const TIMEOUT_MS = 8000;

async function request<T>(path: string, init: RequestInit = {}, timeoutMs = TIMEOUT_MS): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  let response: Response;
  try {
    response = await fetch(path, {
      ...init,
      cache: "no-store",
      credentials: "same-origin",
      signal: controller.signal,
      headers: {
        Accept: "application/json",
        ...(init.body ? { "Content-Type": "application/json" } : {}),
        ...init.headers,
      },
    });
  } catch {
    throw new ApiError("Can't reach the Spudshell agent", null, true);
  } finally {
    clearTimeout(timer);
  }
  // A dev proxy with no upstream answers 5xx with an empty body; treat gateway errors as unreachable.
  if (response.status === 502 || response.status === 503 || response.status === 504) {
    const payload = await response.json().catch(() => null);
    throw new ApiError(payload?.error ?? "Can't reach the Spudshell agent", response.status, !payload?.error);
  }
  if (!response.ok) {
    const payload = await response.json().catch(() => ({}));
    throw new ApiError(payload.error ?? `Request failed (${response.status})`, response.status);
  }
  return (await response.json()) as T;
}

const enc = encodeURIComponent;

// ---- Real endpoints ----
export const getSystemInfo = () => request<SystemInfo>("/api/v1/system/info");
export const getReadiness = () => request<Readiness>("/health/ready");
export const getNetworkStatus = () => request<NetworkStatus>("/api/v1/network/status");
export const listDevices = async () =>
  (await request<{ devices: ManagedDevice[] }>("/api/v1/devices")).devices;
export const getDevice = (id: string) => request<ManagedDevice>(`/api/v1/devices/${enc(id)}`);
export const getDeviceMetrics = (id: string) =>
  request<DeviceTelemetry>(`/api/v1/devices/${enc(id)}/metrics`);
export const getMetricHistory = (id: string, range: MetricRange) =>
  request<MetricHistory>(`/api/v1/devices/${enc(id)}/metrics/history?range=${range}`);
export type LogQuery = { source: string; limit: number; search: string };
export const getLogs = async (id: string, q: LogQuery) =>
  (
    await request<{ entries: LogEntry[] }>(
      `/api/v1/devices/${enc(id)}/logs?source=${enc(q.source)}&limit=${q.limit}&search=${enc(q.search)}`,
    )
  ).entries ?? [];
export const rebootDevice = (id: string) =>
  request<{ action: string; status: string; message: string }>(`/api/v1/devices/${enc(id)}/actions/reboot`, {
    method: "POST",
    body: JSON.stringify({ action: "reboot" }),
  });

// ---- Fixture-backed (replace the body when the endpoint exists) ----
const fixture = async <T>(data: unknown): Promise<T> => structuredClone(data) as T;
export const getAlerts = () => fixture<AlertItem[]>(alertsFixture.alerts);
export const getFleetSettings = () => fixture<FleetSettings>(fleetSettingsFixture);
export const getDockerContainers = (_deviceId: string) =>
  fixture<DockerContainer[]>(dockerFixture.containers);
export const getServices = (_deviceId: string) => fixture<ServiceUnit[]>(servicesFixture.services);
export const getUpdates = (_deviceId: string) => fixture<UpdateItem[]>(updatesFixture.items);
export const getFleetUpdates = () => fixture<FleetUpdateRow[]>(updatesFixture.fleet);
export const getServiceLinks = (_deviceId: string) => fixture<ServiceLink[]>(linksFixture.links);
export const getOsStatus = (_deviceId: string) => fixture<OsStatus>(osStatusFixture);
/** Placeholder for a future "toggle saves" endpoint. Fixtures resolve after a short delay; `fail` simulates an error. */
export const saveSetting = async (_key: string, _value: unknown, fail = false): Promise<void> => {
  await new Promise((r) => setTimeout(r, 250));
  if (fail) throw new ApiError("Could not save the setting", 500);
};
export const sendTestAlert = async (): Promise<void> => saveSetting("test-alert", true);
export const checkForUpdates = async (): Promise<void> => saveSetting("check-updates", true);

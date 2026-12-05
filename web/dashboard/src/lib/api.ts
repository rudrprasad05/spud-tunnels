export type SystemInfo = {
  application: string;
  version: string;
  build_commit: string;
  build_time: string;
  environment: string;
};
export type Readiness = { status: string; database: string };
export type NetworkStatus = { network: string; device: string; device_id: string; overlay: string; control: string; revision: number };
export type Peer = { ID: string; Name: string; Overlay: string; State: string; Path: string; Revoked: boolean };
export type NetworkPeers = { peers: Peer[]; cached_revision: number };
export type DeviceStatus = "enrolled" | "provisioning" | "online" | "degraded" | "offline" | "error";
export type CpuMetrics = { model: string | null; architecture: string; physicalCores: number | null; logicalCores: number; usagePercent: number | null; currentFrequencyMHz: number | null; minFrequencyMHz: number | null; maxFrequencyMHz: number | null; perCoreUsagePercent?: number[] };
export type MemoryMetrics = { totalBytes: number; usedBytes: number; availableBytes: number; usagePercent: number; swapTotalBytes?: number; swapUsedBytes?: number };
export type StorageVolume = { device: string | null; mountPoint: string; filesystem: string | null; totalBytes: number; usedBytes: number; availableBytes: number; usagePercent: number };
export type TemperatureSensor = { name: string; valueCelsius: number };
export type FanSensor = { name: string; rpm: number };
export type NetworkInterface = { name: string; state: string; mac?: string; addresses: string[]; receivedBytes: number; transmittedBytes: number };
export type DeviceTelemetry = { collectedAt: string; cpu: CpuMetrics; memory: MemoryMetrics; storage: StorageVolume[]; temperatures?: TemperatureSensor[]; fans?: FanSensor[]; uptimeSeconds: number; bootTime?: string; hostname: string; os: string; osVersion: string; kernel: string; architecture: string; agentVersion: string; overlayIp?: string; lanIps: string[]; network: NetworkInterface[] };
export type ManagedDevice = { id: string; name: string; hostname: string; status: DeviceStatus; os: string | null; osVersion: string | null; architecture: string | null; kernel: string | null; agentVersion: string | null; overlayIp: string | null; lanIps: string[]; uptimeSeconds: number | null; lastSeenAt: string | null; metrics?: DeviceTelemetry; stale: boolean };
export type LogEntry = { timestamp: string; level?: string; source: string; message: string };
export type MetricPoint = { timestamp: string; cpuUsagePercent: number | null; cpuFrequencyMHz: number | null; memoryUsedBytes: number | null; memoryAvailableBytes: number | null; memoryUsagePercent: number | null; storageUsedBytes: number | null; storageAvailableBytes: number | null; storageUsagePercent: number | null; cpuTemperatureCelsius: number | null; fanRpm: number | null };
export type MetricHistory = { range: string; from: string; to: string; resolution: string; points: MetricPoint[] };
export async function getJSON<T>(
  fetcher: typeof fetch,
  path: string,
): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 3000);
  try {
    const response = await fetcher(path, {
      cache: "no-store",
      signal: controller.signal,
    });
    if (!response.ok) throw new Error(`Request failed (${response.status})`);
    return (await response.json()) as T;
  } finally {
    clearTimeout(timer);
  }
}
export async function sendJSON<T>(fetcher: typeof fetch, path: string, method: "POST", body: unknown): Promise<T> {
  const response = await fetcher(path, { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body), cache: "no-store" });
  if (!response.ok) { const payload = await response.json().catch(() => ({})); throw new Error(payload.error ?? `Request failed (${response.status})`); }
  return (await response.json()) as T;
}

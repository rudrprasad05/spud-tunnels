/**
 * The only module that talks to the Spudshell agent. Types mirror the Go
 * structs in internal/api and internal/collectors; internal/api/contract_test.go
 * fails when a field used here disappears from the backend.
 */

// ---- Errors and requests ----
export class ApiError extends Error {
  readonly status: number | null;
  readonly unreachable: boolean;
  readonly body: Record<string, unknown>;
  constructor(
    message: string,
    status: number | null,
    unreachable = false,
    body: Record<string, unknown> = {},
  ) {
    super(message);
    this.name = "ApiError";
    this.status = status;
    this.unreachable = unreachable;
    this.body = body;
  }
}

const TIMEOUT_MS = 10_000;
let csrf = "";
export const setCsrf = (t: string) => {
  csrf = t;
};
let onUnauthenticated: (() => void) | null = null;
export const setUnauthenticatedHandler = (fn: () => void) => {
  onUnauthenticated = fn;
};

async function request<T>(path: string, init: RequestInit = {}, timeoutMs = TIMEOUT_MS): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  const method = (init.method ?? "GET").toUpperCase();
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
        ...(method !== "GET" && csrf ? { "X-CSRF-Token": csrf } : {}),
        ...init.headers,
      },
    });
  } catch {
    throw new ApiError("Can't reach the Spudshell agent", null, true);
  } finally {
    clearTimeout(timer);
  }
  if (!response.ok) {
    const payload = (await response.json().catch(() => ({}))) as Record<string, unknown>;
    const message = (payload.error as string | undefined) ?? `Request failed (${response.status})`;
    if (response.status === 401 && !path.startsWith("/api/v1/session")) onUnauthenticated?.();
    const gateway = [502, 503, 504].includes(response.status);
    throw new ApiError(
      message,
      response.status,
      payload.unreachable === true || (gateway && !payload.error),
      payload,
    );
  }
  return (await response.json()) as T;
}

const enc = encodeURIComponent;
const dev = (id: string, rest = "") => `/api/v1/devices/${enc(id)}${rest}`;
const send = <T>(method: string, path: string, body?: unknown) =>
  request<T>(path, { method, body: body === undefined ? undefined : JSON.stringify(body) });

// ---- Session ----
export type SessionInfo = {
  initialised: boolean;
  authenticated: boolean;
  csrfToken?: string;
  deviceId: string;
  deviceName: string;
  version: string;
  apiVersion: number;
  devMode: boolean;
  certWarning?: string;
};
export const getSessionInfo = async () => {
  const s = await request<SessionInfo>("/api/v1/session");
  setCsrf(s.csrfToken ?? "");
  return s;
};
export const login = async (password: string, code: string) => {
  const s = await send<SessionInfo>("POST", "/api/v1/session", { password, code });
  setCsrf(s.csrfToken ?? "");
  return s;
};
export const logout = () => send<{ ok: boolean }>("DELETE", "/api/v1/session");
export const changePassword = (currentPassword: string, newPassword: string) =>
  send<{ ok: boolean; recoveryCodes?: string[] }>("POST", "/api/v1/session/password", {
    currentPassword,
    newPassword,
  });

export type SystemInfo = {
  hub: { version: string; commit: string; buildTime: string; goVersion: string; os: string; arch: string };
  hubDeviceId: string;
  hubDeviceName: string;
  apiVersion: number;
  peerApiVersion: number;
  devMode: boolean;
  startedAt: number;
};
export const getSystemInfo = () => request<SystemInfo>("/api/v1/system/info");

// ---- Devices (fleet) ----
export type Reachability = "online" | "unreachable" | "stale" | "offline";
export type Counts = {
  failedUnits: number | null;
  failingChecks: number | null;
  containersDown: number | null;
  containersTotal: number | null;
  pendingUpdates: number | null;
  rebootRequired: boolean | null;
  incidentsFiring: number;
  incidentsCritical: number;
};
export type Endpoint = { kind: string; address: string };
export type ManagedDevice = {
  id: string;
  name: string;
  hostname?: string;
  os?: string;
  osVersion?: string;
  architecture?: string;
  kernel?: string;
  agentVersion: string;
  peerApiMax: number;
  uptimeSeconds: number | null;
  bootTime?: number;
  cpuUsagePercent: number | null;
  memoryUsagePercent: number | null;
  storageUsagePercent: number | null;
  optins: Record<string, boolean>;
  collectors: Record<string, string>;
  counts: Counts;
  transport?: { kind: string; running: boolean; state: string; addresses: string[]; dnsName?: string };
  maintenanceUntil?: number;
  certWarning?: boolean;
  collectedAt: number;
  reachability: Reachability;
  path: string;
  isHub: boolean;
  lastSeenAt?: number;
  lastError?: string;
  endpoints: Endpoint[];
  versionSkew: boolean;
  skewNote?: string;
  fingerprint: string;
  pairedAt: number;
  /** "" or absent: initials; "preset:<name>"; or a small data:image URL. */
  icon?: string;
  /** Armed for Wake-on-LAN. */
  wol?: boolean;
};
export type AlertEmailConfig = {
  enabled: boolean;
  hasKey: boolean;
  keyHint?: string;
  from: string;
  to: string[];
  dailyCap: number;
  minSeverity: "warning" | "critical";
};
export type AlertDelivery = {
  state: "not-configured" | "disabled" | "ok" | "failing" | "capped";
  note: string;
  lastSentAt?: number;
  lastError?: string;
  sentToday: number;
};
export type AlertEmailInfo = { config: AlertEmailConfig; delivery: AlertDelivery };
export type AlertEmailPatch = Partial<{
  enabled: boolean;
  apiKey: string;
  clearKey: boolean;
  from: string;
  to: string[];
  dailyCap: number;
  minSeverity: string;
}>;
export const getAlertEmail = () => request<AlertEmailInfo>("/api/v1/fleet/alert-email");
export const putAlertEmail = (p: AlertEmailPatch) =>
  send<AlertEmailInfo>("PUT", "/api/v1/fleet/alert-email", p);
export const testAlertEmail = () => send<AlertEmailInfo>("POST", "/api/v1/fleet/alert-email/test");

export const listDevices = () => request<{ devices: ManagedDevice[]; hubId: string }>("/api/v1/devices");
export const getDevice = (id: string) => request<ManagedDevice>(dev(id));
export const createPairingCode = () =>
  send<{ code: string; expiresAt: number; joinAddresses: string[]; fingerprint: string }>(
    "POST",
    "/api/v1/fleet/pairing-codes",
  );
export const renameDevice = (id: string, name: string) => send<ManagedDevice>("PATCH", dev(id), { name });
export const setDeviceIcon = (id: string, icon: string) => send<ManagedDevice>("PATCH", dev(id), { icon });
export const setDeviceEndpoints = (id: string, endpoints: Endpoint[]) =>
  send<ManagedDevice>("PATCH", dev(id), { endpoints });
export const removeDevice = (id: string) => send<{ removed: boolean }>("DELETE", dev(id));

/** A paired phone: signs in with its own key, holds no fleet state. */
export type PhoneClient = {
  id: string;
  name: string;
  pairedAt: number;
  expiresAt: number;
  expired: boolean;
  /** When the phone last called this device. */
  lastSeenHere?: number;
};
export const listPhones = () => request<PhoneClient[]>("/api/v1/clients");
export const removePhone = (id: string) =>
  send<{ ok: boolean }>("DELETE", `/api/v1/clients/${encodeURIComponent(id)}`);

export type Outage = { from: number; to: number };
export type UptimeHistory = {
  range: string;
  from: number;
  to: number;
  boots: number[];
  bootsAvailable: boolean;
  outages: Outage[];
  availabilityPercent: number | null;
};
export const getUptime = (id: string, range: string) =>
  request<UptimeHistory>(dev(id, `/uptime?range=${range}`));

export type CompareSeries = {
  deviceId: string;
  name: string;
  state: "ok" | "unreachable" | "disabled" | "error";
  reason?: string;
  points: [number, number, number, number][];
};
export type CompareCurrent = Pick<
  ManagedDevice,
  | "id"
  | "name"
  | "reachability"
  | "cpuUsagePercent"
  | "memoryUsagePercent"
  | "storageUsagePercent"
  | "uptimeSeconds"
  | "os"
  | "architecture"
  | "agentVersion"
  | "counts"
>;
export const getCompare = (ids: string[], metric: string, range: string, subject?: string) =>
  request<{ metric: string; range: string; series: CompareSeries[]; current: CompareCurrent[] }>(
    `/api/v1/compare?devices=${ids.map(enc).join(",")}&metric=${enc(metric)}&range=${range}${subject ? `&subject=${enc(subject)}` : ""}`,
  );

// ---- Collection state ----
export type Collection = {
  state: "supported" | "unsupported" | "disabled" | "error";
  reason?: string;
  asOf?: number;
};

// ---- Telemetry ----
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
  temperatures?: { name: string; valueCelsius: number }[];
  fans?: { name: string; rpm: number }[];
  uptimeSeconds: number;
  bootTime?: string;
  hostname: string;
  os: string;
  osVersion: string;
  kernel: string;
  architecture: string;
  agentVersion: string;
  lanIps: string[];
  network: NetworkInterface[];
  load?: { one: number; five: number; fifteen: number };
  pressure?: { resource: string; kind: string; avg10: number; avg60: number; avg300: number }[];
};
export const getDeviceMetrics = (id: string) =>
  request<{ collection: Collection; telemetry?: DeviceTelemetry }>(dev(id, "/metrics"));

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
  load1: number | null;
  load5: number | null;
  load15: number | null;
};
export type MetricRange = "1h" | "6h" | "24h" | "7d" | "30d";
export const METRIC_RANGES: MetricRange[] = ["1h", "6h", "24h", "7d", "30d"];
export type MetricHistory = {
  collection: Collection;
  range: string;
  from: string;
  to: string;
  resolution?: string;
  points: MetricPoint[];
};
export const getMetricHistory = (id: string, range: MetricRange) =>
  request<MetricHistory>(dev(id, `/metrics/history?range=${range}`));

export type Series = { name: string; subject?: string; points: [number, number, number, number][] };
export const getSeries = (id: string, names: string[], range: MetricRange, subject?: string) =>
  request<{
    collection: Collection;
    range: string;
    resolution?: string;
    from?: number;
    to?: number;
    series: Series[];
  }>(
    dev(
      id,
      `/metrics/series?names=${names.map(enc).join(",")}&range=${range}${subject ? `&subject=${enc(subject)}` : ""}`,
    ),
  );

// ---- Processes, storage, network, battery, security ----
export type Process = {
  pid: number;
  user: string;
  name: string;
  cpuPercent: number;
  memoryBytes: number;
  uptimeSeconds: number;
  cmdline?: string;
  startTicks: number;
};
export type ProcessSnapshot = {
  topCpu: Process[];
  topMemory: Process[];
  cpuKnown: boolean;
  commandLines: boolean;
  total: number;
};
export const getProcesses = (id: string) =>
  request<{ collection: Collection; processes?: ProcessSnapshot; endEnabled: boolean }>(
    dev(id, "/processes"),
  );

export type DiskHealth = {
  device: string;
  model?: string;
  supported: boolean;
  reason?: string;
  passed?: boolean;
  temperatureCelsius?: number;
  powerOnHours?: number;
  reallocatedSectors?: number;
  pendingSectors?: number;
  uncorrectableSectors?: number;
  percentageUsed?: number;
  mediaErrors?: number;
};
export type Forecast = {
  mount: string;
  usedBytes: number;
  totalBytes: number;
  slopeBytesPerDay: number;
  daysUntilFull: number | null;
  state: "filling" | "not_filling" | "insufficient_history";
  historyHours: number;
  note?: string;
};
export type StorageInfo = {
  metrics: Collection;
  health: Collection;
  volumes?: StorageVolume[];
  asOf?: number;
  forecast?: Forecast[];
  disks?: DiskHealth[];
  healthAsOf?: number;
};
export const getStorage = (id: string) => request<StorageInfo>(dev(id, "/storage"));

export type Listener = {
  protocol: string;
  address: string;
  port: number;
  process?: string;
  pid?: number;
  allInterfaces: boolean;
  ownerKnown: boolean;
  web?: string;
};
export type NetworkInfo = {
  metrics: Collection;
  throughput: Collection;
  ports: Collection;
  interfaces?: NetworkInterface[];
  currentRates?: Record<string, Record<string, number>>;
  listeners?: Listener[];
  portsAsOf?: number;
};
export const getNetwork = (id: string) => request<NetworkInfo>(dev(id, "/network"));

export type Battery = {
  present: boolean;
  chargePercent?: number;
  status?: string;
  healthPercent?: number;
  cycleCount?: number;
};
export const getBattery = (id: string) =>
  request<{ collection: Collection; battery?: Battery }>(dev(id, "/battery"));

export type SecuritySummary = {
  recentLogins: { time: number; kind: string; user: string; source: string; method?: string }[];
  failures24h: { source: string; count: number }[];
  failures7d: { source: string; count: number }[];
};
export const getSecurity = (id: string) =>
  request<{ collection: Collection; summary?: SecuritySummary }>(dev(id, "/security"));

// ---- Logs ----
export type LogEntry = {
  timestamp: string;
  ts: number;
  level?: string;
  source: string;
  unit?: string;
  message: string;
};
export type LogQuery = {
  source: string;
  level: string;
  search: string;
  unit: string;
  container: string;
  range: string;
  limit: number;
  before?: number;
};
export type LogPage = {
  collection: Collection;
  entries: LogEntry[];
  hasMore: boolean;
  nextBefore?: number;
  sources: Record<string, { state: string; reason?: string }>;
};
export const getLogs = (id: string, q: LogQuery) => {
  const p = new URLSearchParams();
  if (q.source && q.source !== "all") p.set("source", q.source);
  if (q.level) p.set("level", q.level);
  if (q.search) p.set("search", q.search);
  if (q.unit) p.set("unit", q.unit);
  if (q.container) p.set("container", q.container);
  if (q.range) p.set("range", q.range);
  p.set("limit", String(q.limit));
  if (q.before) p.set("before", String(q.before));
  return request<LogPage>(dev(id, `/logs?${p}`));
};
export const getLogSources = (id: string) =>
  request<{ units: string[]; containers: string[]; files: string[] }>(dev(id, "/logs/units"));

// ---- Docker, services, checks ----
export type DockerContainer = {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  health?: string;
  restartCount: number;
  cpuPercent: number | null;
  memoryBytes: number | null;
  memoryLimit?: number;
  ports: string[];
};
export type DockerInfo = {
  collection: Collection;
  docker?: { available: boolean; reason?: string; containers: DockerContainer[] };
};
export const getDocker = (id: string) => request<DockerInfo>(dev(id, "/docker"));

export type Unit = {
  name: string;
  description?: string;
  load: string;
  active: string;
  sub: string;
  watched: boolean;
  failed: boolean;
  restarts?: number;
  result?: string;
  activeSince?: string;
  restartable: boolean;
};
export type Timer = { name: string; activates: string; next?: number; last?: number; lastResult?: string };
export type Check = {
  id: string;
  name: string;
  type: "http" | "tcp" | "tls";
  target: string;
  intervalSeconds: number;
  timeoutSeconds: number;
  expect?: string;
  warnDays: number;
  failDays: number;
  enabled: boolean;
};
export type CheckResult = {
  checkId: string;
  time: number;
  state: "passing" | "warning" | "failing";
  latencyMs: number;
  detail: string;
  value?: number;
};
export type ServicesInfo = {
  collection: Collection;
  checksCollection: Collection;
  units?: Unit[];
  timers?: Timer[];
  checks: { check: Check; result?: CheckResult }[];
  restartAllowlist: string[];
  restartEnabled: boolean;
  watched: string[];
};
export const getServices = (id: string) => request<ServicesInfo>(dev(id, "/services"));
export const setWatchedUnits = (id: string, units: string[]) =>
  send<{ units: string[] }>("PUT", dev(id, "/services/watch"), { units });
export type CheckInput = Omit<Check, "id" | "enabled"> & { enabled?: boolean };
export const createCheck = (id: string, c: CheckInput) => send<Check>("POST", dev(id, "/checks"), c);
export const updateCheck = (id: string, cid: string, c: CheckInput) =>
  send<Check>("PUT", dev(id, `/checks/${enc(cid)}`), c);
export const deleteCheck = (id: string, cid: string) =>
  send<{ deleted: boolean }>("DELETE", dev(id, `/checks/${enc(cid)}`));
export const runCheck = (id: string, cid: string) =>
  send<CheckResult>("POST", dev(id, `/checks/${enc(cid)}/run`));

// ---- OS, Tailscale, incidents, updates ----
export type OsStatus = {
  packageManager: string;
  pendingUpdates: number | null;
  securityUpdates: number | null;
  rebootRequired: boolean | null;
  rebootNote?: string;
  packages: { name: string; available: string; security: boolean }[];
  timezone?: string;
  ntpSynced: boolean | null;
  packagesNote?: string;
};
export const getOsStatus = (id: string) =>
  request<{ collection: Collection; status?: OsStatus }>(dev(id, "/os-status"));

export type TransportStatus = {
  kind: string;
  available: boolean;
  running: boolean;
  state: string;
  addresses: string[];
  dnsName?: string;
  version?: string;
  error?: string;
  peers: {
    name: string;
    addresses: string[];
    path: string;
    online: boolean;
    lastSeen?: string;
    os?: string;
  }[];
};
export type TailscaleInfo = {
  transports: TransportStatus[];
  asOf?: number;
  fleetPeers: {
    id: string;
    name: string;
    reachability: Reachability;
    path: string;
    lastSeen?: number;
    agentVersion?: string;
  }[];
};
export const getTailscale = (id: string) => request<TailscaleInfo>(dev(id, "/tailscale"));

export type Incident = {
  id: number;
  rule: string;
  subject?: string;
  severity: "info" | "warning" | "critical";
  state: "firing" | "resolved";
  message: string;
  since: number;
  resolvedAt?: number;
  value?: number;
};
export type AlertRuleInfo = {
  rule: {
    id: string;
    name: string;
    description: string;
    source: string;
    threshold?: number;
    forSeconds?: number;
  };
  active: boolean;
};
export type IncidentsInfo = {
  firing: Incident[];
  history: Incident[];
  rules: AlertRuleInfo[];
  delivery: { state: string; note: string };
};
export const getIncidents = (id: string) => request<IncidentsInfo>(dev(id, "/incidents"));

export type UpdateStatus = {
  installedVersion: string;
  channel: string;
  latestVersion?: string;
  latestUrl?: string;
  publishedAt?: string;
  lastChecked?: number;
  lastError?: string;
  updateAvailable: boolean;
  installAvailable: boolean;
  installNote: string;
  autoUpdate: boolean;
  delayHours: number;
  nextAutoInstall?: number;
  install?: UpdateInstallState;
  history: UpdateEvent[];
};
export type UpdateInstallState = {
  state: "idle" | "running" | "installed" | "rolled_back" | "failed";
  phase?: string;
  version?: string;
  from?: string;
  error?: string;
  startedAt?: number;
  finishedAt?: number;
  badVersions: string[];
  helperVersion: string;
  supported: boolean;
  reason?: string;
};
export type UpdateEvent = {
  at: number;
  from: string;
  to: string;
  outcome: "installed" | "rolled_back" | "failed";
  error?: string;
};
export const getUpdates = (id: string) => request<UpdateStatus>(dev(id, "/updates"));
export const checkForUpdates = (id: string) =>
  send<{ status: UpdateStatus; ok: boolean }>("POST", dev(id, "/updates/check"));
export const installUpdate = (id: string, force = false) =>
  send<UpdateStatus>("POST", dev(id, "/updates/install"), { force });
export const rollbackUpdate = (id: string) => send<UpdateStatus>("POST", dev(id, "/updates/rollback"));

// ---- Audit, diagnostics ----
export type AuditEntry = {
  id: number;
  time: number;
  actor: string;
  originHub?: string;
  action: string;
  subject?: string;
  outcome: string;
  detail?: string;
};
export const getAudit = (id: string, before?: number, action?: string) =>
  request<{ entries: AuditEntry[]; nextBefore: number }>(
    dev(id, `/audit?limit=50${before ? `&before=${before}` : ""}${action ? `&action=${enc(action)}` : ""}`),
  );

export type Diagnostics = {
  format: string;
  generatedAt: string;
  device: { id: string; name: string; fingerprint: string };
  agent: {
    build: {
      version: string;
      commit: string;
      buildTime: string;
      goVersion: string;
      os: string;
      arch: string;
    };
    startedAt: number;
    agentUptimeSeconds: number;
    hostUptimeSeconds: number;
    schemaVersion: number;
    apiVersion: number;
    peerApiVersion: number;
    devMode: boolean;
  };
  helper: { available: boolean; note?: string };
  collectors: { name: string; optIn: string; state: string; reason?: string; lastRun?: number }[];
  storage: StorageUsage;
  retention: { days: number; quotaMb: number };
  certificate: {
    source: string;
    subject?: string;
    notAfter?: string;
    daysLeft?: number;
    trusted?: boolean;
  } | null;
  transport: TransportStatus[];
  peers: {
    id: string;
    name: string;
    reachability: Reachability;
    path: string;
    lastSeen?: number;
    lastError?: string;
    agentVersion?: string;
  }[];
  recentErrors: LogEntry[];
  alertDelivery: { state: string; note: string };
};
export const getDiagnostics = (id: string) => request<Diagnostics>(dev(id, "/diagnostics"));
export const diagnosticsBundleUrl = (id: string) => dev(id, "/diagnostics/bundle");

// ---- Layout ----
export type WidgetInstance = {
  id: string;
  type: string;
  span: number;
  rows: number;
  title?: string;
  config?: Record<string, string>;
};
export type Layout = { version: number; widgets: WidgetInstance[] };
export type LayoutState = {
  layout: Layout;
  custom: boolean;
  revision: number;
  default: Layout;
  widgetTypes: string[];
};
export const getLayout = (id: string) => request<LayoutState>(dev(id, "/layout"));
export const saveLayout = (id: string, layout: Layout, revision: number) =>
  send<{ layout: Layout; revision: number }>("PUT", dev(id, "/layout"), { layout, revision });
export const resetLayout = (id: string) => send<{ layout: Layout }>("DELETE", dev(id, "/layout"));
export const exportLayout = (id: string) =>
  request<{ format: string; formatVersion: number; layout: Layout }>(dev(id, "/layout/export"));
export const importLayout = (id: string, file: unknown) =>
  send<{ layout: Layout }>("POST", dev(id, "/layout/import"), file);

// ---- Notes, links ----
export const getNotes = (id: string) => request<{ text: string; updatedAt?: string }>(dev(id, "/notes"));
export const saveNotes = (id: string, text: string) =>
  send<{ text: string }>("PUT", dev(id, "/notes"), { text });

export type ServiceLink = { id: string; label: string; scheme: "http" | "https"; port: number; path: string };
export type LinkInput = Omit<ServiceLink, "id">;
export const getLinks = (id: string) => request<{ links: ServiceLink[] }>(dev(id, "/links"));
export const createLink = (id: string, l: LinkInput) => send<ServiceLink>("POST", dev(id, "/links"), l);
export const updateLink = (id: string, lid: string, l: LinkInput) =>
  send<ServiceLink>("PUT", dev(id, `/links/${enc(lid)}`), l);
export const deleteLink = (id: string, lid: string) =>
  send<{ deleted: boolean }>("DELETE", dev(id, `/links/${enc(lid)}`));
export const getLinkSuggestions = (id: string) =>
  request<{ collection: Collection; suggestions: { port: number; scheme: string; title?: string }[] }>(
    dev(id, "/links/suggestions"),
  );

// ---- Settings and opt-ins ----
export type CatalogEntry = {
  key: string;
  title: string;
  description: string;
  privacy: string;
  estimatedBytesPerDay: number;
  sensitive: boolean;
};
export type StorageUsage = {
  databaseBytes: number;
  quotaBytes: number;
  percent: number;
  rows: Record<string, number>;
  oldestSample?: number;
  auditRows: number;
};
export type DeviceSettings = {
  displayName: string;
  optins: Record<string, boolean>;
  catalog: CatalogEntry[];
  retentionDays: number;
  quotaMb: number;
  commandLines: boolean;
  logFiles: string[];
  updateChannel: "stable" | "prerelease";
  autoUpdate: boolean;
  updateDelayHours: number;
  estimateBytes: number;
  usage: StorageUsage;
  collectors: { name: string; optIn: string; state: string; reason?: string; lastRun?: number }[];
  setupConfirmed: boolean;
};
export const getSettings = (id: string) => request<DeviceSettings>(dev(id, "/settings"));
export type SettingsPatch = Partial<{
  displayName: string;
  retentionDays: number;
  quotaMb: number;
  commandLines: boolean;
  logFiles: string[];
  updateChannel: string;
  autoUpdate: boolean;
  updateDelayHours: number;
}>;
export const updateSettings = (id: string, p: SettingsPatch) =>
  send<DeviceSettings>("PUT", dev(id, "/settings"), p);
export const setOptin = (
  id: string,
  key: string,
  body: { enabled: boolean; data?: "keep" | "delete"; acknowledged?: boolean },
) => send<DeviceSettings>("PUT", dev(id, `/settings/optins/${enc(key)}`), body);
export const getAllowlist = (id: string) =>
  request<{ units: string[]; note?: string; editable: boolean; howToEdit: string }>(
    dev(id, "/restart-allowlist"),
  );

// ---- Wake-on-LAN ----
export type WoLStatus = {
  iface: string;
  supported: boolean;
  enabled: boolean;
  persisted: boolean;
  modes: string;
  reason?: string;
  dryRun?: boolean;
};
export type WoLIface = { name: string; mac: string; subnet: string; broadcast: string; status?: WoLStatus };
export type DeviceWoL = { enabledIface: string; helper: boolean; interfaces: WoLIface[] };
export const getDeviceWoL = (id: string) => request<DeviceWoL>(dev(id, "/wol"), {}, 30_000);
/** Arming the NIC runs ethtool, systemctl and nmcli through the helper: allow more time. */
export const setDeviceWoL = (id: string, enabled: boolean, iface: string) =>
  request<DeviceWoL>(dev(id, "/wol"), { method: "PUT", body: JSON.stringify({ enabled, iface }) }, 30_000);

export type WakeRelay = { id: string; name: string };
export type WakeTargetEntry = {
  id: string;
  name: string;
  kind: "device" | "manual";
  mac?: string;
  subnet?: string;
  icon?: string;
  enabled: boolean;
  reachability?: Reachability;
  reason?: string;
  relays: WakeRelay[];
};
export type WoLOverview = { targets: WakeTargetEntry[]; awake: WakeRelay[]; hubId: string };
export const getWoL = () => request<WoLOverview>("/api/v1/wol");
export type WakeResult = { sent: boolean; relayId: string; relay: string; broadcast: string[] };
export const wake = (target: string, relay?: string) =>
  request<WakeResult>(
    "/api/v1/wol/wake",
    { method: "POST", body: JSON.stringify({ target, relay: relay ?? "" }) },
    30_000,
  );
export type WakeTargetInput = { name: string; mac: string; subnet?: string };
export const createWakeTarget = (t: WakeTargetInput) =>
  send<WakeTargetEntry>("POST", "/api/v1/wol/targets", t);
export const updateWakeTarget = (id: string, t: WakeTargetInput) =>
  send<WakeTargetEntry>("PUT", `/api/v1/wol/targets/${enc(id)}`, t);
export const deleteWakeTarget = (id: string) =>
  send<{ removed: boolean }>("DELETE", `/api/v1/wol/targets/${enc(id)}`);

// ---- Actions ----
export type ProcessSignal = "term" | "kill";
export const endProcess = (id: string, p: Process, signal: ProcessSignal) =>
  send<{ pid: number; name: string; signal: ProcessSignal; exited: boolean; dryRun?: boolean }>(
    "POST",
    dev(id, "/actions/end-process"),
    { pid: p.pid, startTicks: p.startTicks, name: p.name, signal, deviceId: id },
  );
export type PowerAction = "reboot" | "shutdown";
export const powerDevice = (id: string, action: PowerAction, confirm: string) =>
  send<{ action: string; status: string; dryRun: boolean; message: string; maintenanceUntil?: number }>(
    "POST",
    dev(id, `/actions/${action}`),
    { action, deviceId: id, confirm },
  );
export const restartUnit = (id: string, unit: string) =>
  send<{ unit: string; status: string; dryRun: boolean }>("POST", dev(id, "/actions/restart-unit"), {
    unit,
    deviceId: id,
    confirm: unit,
  });

// ---- Storage map (STM-001..003) ----
export type StorageNode = {
  name: string;
  path?: string;
  itemId?: string;
  bytes: number;
  files: number;
  dir: boolean;
  deletable: boolean;
  other?: boolean;
  children?: StorageNode[];
};
export type StorageView = {
  state: "none" | "running" | "done" | "failed";
  root?: string;
  finishedAt?: number;
  seen: number;
  skipped: number;
  truncated?: boolean;
  error?: string;
  node?: StorageNode;
  roots: string[];
  allowlist: string[];
};
export type StorageMap = { enabled: boolean; deleteEnabled: boolean; error?: string; view?: StorageView };
export type TrashItem = {
  id: string;
  root: string;
  path: string;
  name: string;
  dir: boolean;
  bytes: number;
  trashedAt: number;
};
type StorageResult = { item: TrashItem; dryRun?: boolean };

/** Moving or purging a large folder takes longer than an ordinary request. */
const storageAction = (id: string, action: string, body: object) =>
  request<StorageResult>(
    dev(id, `/actions/${action}`),
    { method: "POST", body: JSON.stringify({ ...body, deviceId: id }) },
    90_000,
  );
export const getStorageMap = (id: string, path: string) =>
  request<StorageMap>(dev(id, `/storage/map${path ? `?path=${enc(path)}` : ""}`), {}, 30_000);
export const scanStorage = (id: string, path: string) =>
  send<StorageView>("POST", dev(id, "/storage/map/scan"), { path });
export const getTrash = (id: string) => request<{ items: TrashItem[] }>(dev(id, "/storage/trash"));
export const trashPath = (id: string, n: StorageNode, confirm: string) =>
  storageAction(id, "trash", { path: n.path, itemId: n.itemId, confirm });
export const restoreTrash = (id: string, t: TrashItem) =>
  storageAction(id, "trash-restore", { root: t.root, id: t.id });
export const purgeTrash = (id: string, t: TrashItem, confirm: string) =>
  storageAction(id, "trash-purge", { root: t.root, id: t.id, confirm });

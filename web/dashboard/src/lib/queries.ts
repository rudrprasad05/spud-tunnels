import { keepPreviousData, useQueries, useQuery } from "@tanstack/react-query";
import * as api from "@/lib/api";
import type { LogQuery, MetricRange } from "@/lib/api";

export const POLL_MS = 15_000;
/** Poll while the tab is visible; TanStack pauses interval refetch when hidden. */
const poll = {
  refetchInterval: POLL_MS,
  refetchIntervalInBackground: false,
  staleTime: POLL_MS - 1000,
  retry: 1,
  retryDelay: 1000,
} as const;
/** Slow-changing data: refresh occasionally. */
const slow = { ...poll, refetchInterval: 60_000, staleTime: 50_000 } as const;

export const qk = {
  devices: ["devices"] as const,
  device: (id: string) => ["device", id] as const,
  info: ["system-info"] as const,
};
const k = (name: string, id: string | undefined, ...rest: unknown[]) => [name, id ?? "", ...rest];

export const useDevices = () =>
  useQuery({ queryKey: qk.devices, queryFn: async () => (await api.listDevices()).devices, ...poll });
export const useDevice = (id: string | undefined) =>
  useQuery({ queryKey: qk.device(id ?? ""), queryFn: () => api.getDevice(id!), enabled: !!id, ...poll });
export const useSystemInfo = () =>
  useQuery({ queryKey: qk.info, queryFn: api.getSystemInfo, staleTime: 60_000, retry: 0 });

type Id = string | undefined;
export const useDeviceMetrics = (id: Id) =>
  useQuery({
    queryKey: k("metrics", id),
    queryFn: () => api.getDeviceMetrics(id!),
    enabled: !!id,
    ...poll,
    retry: 0,
  });
export const useMetricHistory = (id: Id, range: MetricRange) =>
  useQuery({
    queryKey: k("history", id, range),
    queryFn: () => api.getMetricHistory(id!, range),
    enabled: !!id,
    placeholderData: keepPreviousData,
    ...poll,
    retry: 0,
  });
export const useSeries = (id: Id, names: string[], range: MetricRange, subject?: string) =>
  useQuery({
    queryKey: k("series", id, names.join(","), range, subject),
    queryFn: () => api.getSeries(id!, names, range, subject),
    enabled: !!id,
    placeholderData: keepPreviousData,
    ...poll,
    retry: 0,
  });
export const useLogs = (id: Id, q: LogQuery) =>
  useQuery({
    queryKey: k("logs", id, q),
    queryFn: () => api.getLogs(id!, q),
    enabled: !!id,
    placeholderData: keepPreviousData,
    ...poll,
    retry: 0,
  });
export const useLogSources = (id: Id) =>
  useQuery({
    queryKey: k("log-sources", id),
    queryFn: () => api.getLogSources(id!),
    enabled: !!id,
    ...slow,
    retry: 0,
  });

const simple =
  <T>(name: string, fn: (id: string) => Promise<T>, opts: typeof poll | typeof slow = poll) =>
  (id: Id) =>
    useQuery({ queryKey: k(name, id), queryFn: () => fn(id!), enabled: !!id, ...opts, retry: 0 });

export const useProcesses = simple("processes", api.getProcesses);
export const useStorage = simple("storage", api.getStorage);
export const useNetwork = simple("network", api.getNetwork);
export const useBattery = simple("battery", api.getBattery);
export const useSecurity = simple("security", api.getSecurity, slow);
export const useDocker = simple("docker", api.getDocker);
export const useServices = simple("services", api.getServices);
export const useOsStatus = simple("os", api.getOsStatus, slow);
export const useTailscale = simple("tailscale", api.getTailscale);
export const useIncidents = simple("incidents", api.getIncidents);
export const useUpdates = simple("updates", api.getUpdates, slow);
export const useDiagnostics = simple("diagnostics", api.getDiagnostics);
export const useNotes = simple("notes", api.getNotes, slow);
export const useLinks = simple("links", api.getLinks, slow);
export const useLinkSuggestions = simple("link-suggestions", api.getLinkSuggestions, slow);
export const useSettings = simple("settings", api.getSettings, slow);
export const useAllowlist = simple("allowlist", api.getAllowlist, slow);
export const useLayout = (id: Id) =>
  useQuery({
    queryKey: k("layout", id),
    queryFn: () => api.getLayout(id!),
    enabled: !!id,
    staleTime: Infinity,
    retry: 0,
  });
export const useUptime = (id: Id, range: string) =>
  useQuery({
    queryKey: k("uptime", id, range),
    queryFn: () => api.getUptime(id!, range),
    enabled: !!id,
    ...slow,
    retry: 0,
  });
export const useAudit = (id: Id) =>
  useQuery({ queryKey: k("audit", id), queryFn: () => api.getAudit(id!), enabled: !!id, ...slow, retry: 0 });

/** Incidents from every device this hub can currently reach (fan-out, per-device failures tolerated). */
export function useFleetIncidents() {
  const devices = useDevices();
  const ids = (devices.data ?? [])
    .filter((d) => d.reachability === "online" && d.counts.incidentsFiring + 0 >= 0)
    .map((d) => d.id);
  const results = useQueries({
    queries: ids.map((id) => ({
      queryKey: k("incidents", id),
      queryFn: () => api.getIncidents(id),
      ...poll,
      retry: 0,
    })),
  });
  const names = new Map((devices.data ?? []).map((d) => [d.id, d.name]));
  const firing = results.flatMap((r, i) =>
    (r.data?.firing ?? []).map((inc) => ({
      ...inc,
      deviceId: ids[i],
      deviceName: names.get(ids[i]) ?? ids[i],
    })),
  );
  const history = results.flatMap((r, i) =>
    (r.data?.history ?? []).map((inc) => ({
      ...inc,
      deviceId: ids[i],
      deviceName: names.get(ids[i]) ?? ids[i],
    })),
  );
  return { firing, history, loading: results.some((r) => r.isLoading), devices };
}

export const useStorageMap = (id: Id, path: string) =>
  useQuery({
    queryKey: k("storage-map", id, path),
    queryFn: () => api.getStorageMap(id!, path),
    enabled: !!id,
    placeholderData: keepPreviousData,
    // Poll only while a scan is running.
    refetchInterval: (q) => (q.state.data?.view?.state === "running" ? 1500 : false),
    retry: 0,
  });
export const useTrash = (id: Id, enabled: boolean) =>
  useQuery({
    queryKey: k("trash", id),
    queryFn: () => api.getTrash(id!),
    enabled: !!id && enabled,
    retry: 0,
  });

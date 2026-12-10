import { keepPreviousData, useQuery, type UseQueryOptions } from "@tanstack/react-query";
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

export const qk = {
  devices: ["devices"] as const,
  device: (id: string) => ["device", id] as const,
  metrics: (id: string) => ["metrics", id] as const,
  history: (id: string, r: MetricRange) => ["history", id, r] as const,
  logs: (id: string, q: LogQuery) => ["logs", id, q] as const,
  info: ["system-info"] as const,
};

export const useDevices = () => useQuery({ queryKey: qk.devices, queryFn: api.listDevices, ...poll });
export const useDevice = (id: string | undefined) =>
  useQuery({ queryKey: qk.device(id ?? ""), queryFn: () => api.getDevice(id!), enabled: !!id, ...poll });
export const useDeviceMetrics = (id: string | undefined) =>
  useQuery({
    queryKey: qk.metrics(id ?? ""),
    queryFn: () => api.getDeviceMetrics(id!),
    enabled: !!id,
    ...poll,
    retry: 0,
  });
export const useMetricHistory = (id: string | undefined, range: MetricRange) =>
  useQuery({
    queryKey: qk.history(id ?? "", range),
    queryFn: () => api.getMetricHistory(id!, range),
    enabled: !!id,
    placeholderData: keepPreviousData,
    ...poll,
    retry: 0,
  });
export const useLogs = (id: string | undefined, q: LogQuery) =>
  useQuery({
    queryKey: qk.logs(id ?? "", q),
    queryFn: () => api.getLogs(id!, q),
    enabled: !!id,
    placeholderData: keepPreviousData,
    ...poll,
    retry: 0,
  });
export const useSystemInfo = () =>
  useQuery({ queryKey: qk.info, queryFn: api.getSystemInfo, staleTime: 60_000, retry: 0 });

/** Fixture-backed query; never polls. */
export function useFixture<T>(key: unknown[], fn: () => Promise<T>, opts?: Partial<UseQueryOptions<T>>) {
  return useQuery({
    queryKey: ["fixture", ...key],
    queryFn: fn,
    staleTime: Infinity,
    ...opts,
  } as UseQueryOptions<T>);
}

/**
 * After a reboot request the device shows a maintenance state until it reports back
 * (a heartbeat newer than the request plus a short grace period) or 15 minutes pass.
 * Only device IDs and timestamps are stored: nothing sensitive.
 */
import { useSyncExternalStore } from "react";
import type { ManagedDevice } from "@/lib/api";

const KEY = "spudshell.maintenance";
const GRACE_MS = 30_000;
const MAX_MS = 15 * 60_000;
type Entry = { startedAt: number; label: string };
type Map = Record<string, Entry>;

let cache: Map | null = null;
const listeners = new Set<() => void>();
const read = (): Map => {
  if (cache) return cache;
  try {
    cache = JSON.parse(localStorage.getItem(KEY) ?? "{}") as Map;
  } catch {
    cache = {};
  }
  return cache;
};
const write = (m: Map) => {
  cache = m;
  try {
    localStorage.setItem(KEY, JSON.stringify(m));
  } catch {
    /* ignore */
  }
  listeners.forEach((l) => l());
};

export const startMaintenance = (deviceId: string, label = "Rebooting") =>
  write({ ...read(), [deviceId]: { startedAt: Date.now(), label } });
export const useMaintenanceMap = () =>
  useSyncExternalStore((cb) => {
    listeners.add(cb);
    return () => listeners.delete(cb);
  }, read);

/** The active maintenance entry for a device, or null once it has reported back. */
export function activeMaintenance(
  map: Map,
  d: Pick<ManagedDevice, "id" | "lastSeenAt">,
  now = Date.now(),
): Entry | null {
  const e = map[d.id];
  if (!e) return null;
  const seen = d.lastSeenAt ? new Date(d.lastSeenAt).getTime() : 0;
  if (now - e.startedAt > MAX_MS || seen > e.startedAt + GRACE_MS) return null;
  return e;
}

/** One status mapping for badges, dots, the switcher, tables and widgets (ui-design.md §5). */
import type { ManagedDevice } from "@/lib/api";
import { shortAge } from "@/lib/format";

export type Tone = "success" | "warning" | "destructive" | "accent" | "muted" | "outline";
export type StatusInfo = { tone: Tone; label: string; pulse?: boolean; outlineDot?: boolean };

export function deviceStatus(
  d: Pick<ManagedDevice, "reachability" | "lastSeenAt" | "counts" | "maintenanceUntil">,
  now = Date.now(),
): StatusInfo {
  const seen = d.lastSeenAt ? d.lastSeenAt * 1000 : null;
  if (d.maintenanceUntil && d.maintenanceUntil * 1000 > now) return maintenanceStatus("Rebooting");
  switch (d.reachability) {
    case "offline":
      return { tone: "destructive", label: seen ? `Offline · ${shortAge(seen, now)}` : "Offline" };
    case "stale":
      return { tone: "warning", label: `Stale · ${shortAge(seen, now)}` };
    case "unreachable":
      return { tone: "warning", label: "Unreachable from here" };
    default:
      return d.counts.incidentsCritical > 0
        ? { tone: "destructive", label: "Critical alert" }
        : d.counts.incidentsFiring > 0
          ? { tone: "warning", label: "Degraded" }
          : { tone: "success", label: "Online" };
  }
}
export const maintenanceStatus = (label: string): StatusInfo => ({ tone: "accent", label, pulse: true });
export const unsupportedStatus = (label: string): StatusInfo => ({ tone: "outline", label });
export const pathStatus = (path: string): StatusInfo =>
  path === "relay" || path === "derp"
    ? { tone: "warning", label: "Relayed" }
    : path === "direct" || path === "self"
      ? { tone: "success", label: path === "self" ? "This device" : "Direct" }
      : { tone: "muted", label: "Path unknown" };

export function severityTone(sev: string | undefined): Tone {
  switch ((sev ?? "").toLowerCase()) {
    case "critical":
    case "crit":
    case "error":
    case "err":
    case "alert":
    case "emerg":
      return "destructive";
    case "warning":
    case "warn":
      return "warning";
    case "info":
    case "notice":
      return "muted";
    default:
      return "outline";
  }
}
export function stateTone(state: string): Tone {
  switch (state) {
    case "running":
    case "active":
    case "passing":
    case "ok":
    case "up-to-date":
      return "success";
    case "restarting":
    case "unhealthy":
    case "pending":
    case "inactive":
      return "warning";
    case "exited":
    case "failed":
    case "failing":
      return "destructive";
    case "rebooting":
      return "accent";
    default:
      return "muted";
  }
}
export const toneText: Record<Tone, string> = {
  success: "text-success",
  warning: "text-warning",
  destructive: "text-destructive",
  accent: "text-primary",
  muted: "text-muted-foreground",
  outline: "text-muted-foreground",
};

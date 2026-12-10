/** One status mapping for badges, dots, the switcher, tables and widgets (ui-design.md §5). */
import type { ManagedDevice } from "@/lib/api";
import { shortAge } from "@/lib/format";

export type Tone = "success" | "warning" | "destructive" | "accent" | "muted" | "outline";
export type StatusInfo = { tone: Tone; label: string; pulse?: boolean; outlineDot?: boolean };

export function deviceStatus(
  d: Pick<ManagedDevice, "status" | "stale" | "lastSeenAt">,
  now = Date.now(),
): StatusInfo {
  if (d.stale) return { tone: "warning", label: `Stale · ${shortAge(d.lastSeenAt, now)}` };
  switch (d.status) {
    case "online":
      return { tone: "success", label: "Online" };
    case "degraded":
      return { tone: "warning", label: "Degraded" };
    case "offline":
      return {
        tone: "destructive",
        label: d.lastSeenAt ? `Offline · ${shortAge(d.lastSeenAt, now)}` : "Offline",
      };
    case "error":
      return { tone: "destructive", label: "Error" };
    case "provisioning":
      return { tone: "accent", label: "Provisioning", pulse: true };
    case "enrolled":
      return { tone: "muted", label: "Enrolled · no data" };
  }
}
export const maintenanceStatus = (label: string): StatusInfo => ({ tone: "accent", label, pulse: true });
export const unsupportedStatus = (label: string): StatusInfo => ({ tone: "outline", label });
export const pathStatus = (relayed: boolean): StatusInfo =>
  relayed ? { tone: "warning", label: "Relayed" } : { tone: "success", label: "Direct" };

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

/** One status mapping for badges, dots, the switcher, tables and widgets (ui-design.md §5). */
import type { ManagedDevice } from "@/lib/api";
import { shortAge } from "@/lib/format";

export type Tone = "success" | "warning" | "destructive" | "accent" | "muted" | "outline";
/** `reason` says in plain words which rule produced the status (shown on the badge popover). */
export type StatusInfo = {
  tone: Tone;
  label: string;
  pulse?: boolean;
  outlineDot?: boolean;
  reason?: string;
};

type StatusInput = Pick<
  ManagedDevice,
  "reachability" | "lastSeenAt" | "counts" | "maintenanceUntil" | "lastError"
>;

export function deviceStatus(d: StatusInput, now = Date.now()): StatusInfo {
  const seen = d.lastSeenAt ? d.lastSeenAt * 1000 : null;
  const ago = seen ? `${shortAge(seen, now)} ago` : null;
  const err = d.lastError ? ` Last error: ${d.lastError}` : "";
  if (d.maintenanceUntil && d.maintenanceUntil * 1000 > now)
    return {
      ...maintenanceStatus("Rebooting"),
      reason: `A reboot was requested. The device is in a maintenance window until ${new Date(d.maintenanceUntil * 1000).toLocaleTimeString()}.`,
    };
  switch (d.reachability) {
    case "offline":
      return {
        tone: "destructive",
        label: seen ? `Offline · ${shortAge(seen, now)}` : "Offline",
        reason:
          (seen
            ? `No heartbeat for more than 10 minutes (last one ${ago}), and no other device has seen it.`
            : "This hub has never received a heartbeat from it, and no other device has seen it.") + err,
      };
    case "stale":
      return {
        tone: "warning",
        label: seen ? `Stale · ${shortAge(seen, now)}` : "Stale",
        reason:
          (seen
            ? `Missed 3 or more heartbeats (sent every 30 s; last one ${ago}). It becomes Offline after 10 minutes.`
            : "This hub has not probed it yet.") + err,
      };
    case "unreachable":
      return {
        tone: "warning",
        label: "Unreachable from here",
        reason: `Other devices in the fleet still hear from it, but this hub cannot connect to it directly.${err}`,
      };
    default: {
      const { incidentsCritical: crit, incidentsFiring: firing } = d.counts;
      if (crit > 0)
        return {
          tone: "destructive",
          label: "Critical alert",
          reason: `${plural(crit, "critical alert")} firing${firing > crit ? ` (${firing} alerts in total)` : ""}.`,
        };
      if (firing > 0)
        return { tone: "warning", label: "Degraded", reason: `${plural(firing, "alert")} firing.` };
      return {
        tone: "success",
        label: "Online",
        reason: "Heartbeats arrive on time and no alerts are firing.",
      };
    }
  }
}
const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? "" : "s"}`;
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

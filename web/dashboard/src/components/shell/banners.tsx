import { AlertTriangle } from "lucide-react";
import { useAuth } from "@/lib/auth";
import { useCurrentDevice } from "@/hooks/use-device";
import { ApiError } from "@/lib/api";
import { useDevices } from "@/lib/queries";
import { RelTime } from "@/components/kana/time";
import { cn } from "@/lib/utils";

function Banner({ tone, children }: { tone: "warning" | "destructive"; children: React.ReactNode }) {
  return (
    <div
      role="status"
      className={cn(
        "flex items-center gap-2 px-4 py-2 text-xs font-bold md:px-8",
        tone === "warning" ? "bg-warning-soft text-warning" : "bg-destructive-soft text-destructive",
      )}
    >
      <AlertTriangle className="size-4 shrink-0" aria-hidden />
      <div className="min-w-0">{children}</div>
    </div>
  );
}

export function Banners() {
  const auth = useAuth();
  const hub = auth.info?.deviceName ?? "this device";
  const devices = useDevices();
  const { id, device } = useCurrentDevice();
  const unreachable = devices.isError && devices.error instanceof ApiError && devices.error.unreachable;
  const failed = devices.isError && !unreachable;
  return (
    <>
      {unreachable ? (
        <Banner tone="warning">
          Can't reach the Spudshell agent on {hub}.{" "}
          {devices.dataUpdatedAt ? (
            <>
              Showing cached data from <RelTime value={devices.dataUpdatedAt} />.
            </>
          ) : (
            "No cached data yet."
          )}
        </Banner>
      ) : null}
      {failed ? (
        <Banner tone="warning">
          The agent answered with an error: {devices.error.message}. Showing the last data received.
        </Banner>
      ) : null}
      {id &&
      device &&
      !unreachable &&
      (device.reachability === "offline" || device.reachability === "stale") ? (
        <Banner tone="warning">
          Viewing cached data from <RelTime value={device.lastSeenAt ? device.lastSeenAt * 1000 : null} /> —{" "}
          {device.name} is {device.reachability === "offline" ? "offline" : "not reporting"}.
        </Banner>
      ) : id && device && !unreachable && device.reachability === "unreachable" ? (
        <Banner tone="warning">
          {device.name} can't be reached from {hub}, but other devices can still see it. Try opening it from
          another device.
        </Banner>
      ) : null}
      {id && device?.versionSkew ? <Banner tone="warning">{device.skewNote}</Banner> : null}
      {auth.info?.certWarning ? <Banner tone="warning">{auth.info.certWarning}</Banner> : null}
      {auth.info?.devMode ? (
        <Banner tone="warning">
          Development mode: this agent is listening on loopback without Tailscale. Release builds refuse this.
        </Banner>
      ) : null}
    </>
  );
}

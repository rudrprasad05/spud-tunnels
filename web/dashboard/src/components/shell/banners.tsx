import { AlertTriangle } from "lucide-react";
import { useHubName } from "@/hooks/use-hub";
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
  const hub = useHubName();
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
      {id && device && !unreachable && (device.status === "offline" || device.status === "error") ? (
        <Banner tone="warning">
          Viewing cached data from <RelTime value={device.lastSeenAt} /> — {device.name} is{" "}
          {device.status === "error" ? "reporting an error" : "offline"}.
        </Banner>
      ) : id &&
        device &&
        !unreachable &&
        device.stale &&
        device.lastSeenAt &&
        Date.now() - new Date(device.lastSeenAt).getTime() > 90_000 ? (
        <Banner tone="warning">
          {device.name} hasn't reported since <RelTime value={device.lastSeenAt} />. The data shown is cached
          from {hub}.
        </Banner>
      ) : null}
      {/* "Listening outside Tailscale" (UI-002) and "Update failed" banners need agent endpoints that don't exist yet. */}
    </>
  );
}

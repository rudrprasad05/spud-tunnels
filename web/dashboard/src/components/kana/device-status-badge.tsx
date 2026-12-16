import { useState } from "react";
import { Link } from "react-router";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { StatusDot, ToneBadge } from "@/components/kana/status";
import { Badge } from "@/components/ui/badge";
import { useIncidents } from "@/lib/queries";
import { deviceStatus } from "@/lib/status";
import { relativeAge } from "@/lib/format";
import type { ManagedDevice } from "@/lib/api";

const variantOf = {
  success: "success",
  warning: "warning",
  destructive: "destructive",
  accent: "default",
  muted: "muted",
  outline: "outline",
} as const;

/**
 * Status badge that explains itself: click it to see which rule set the status
 * and, for Degraded / Critical alert, the alerts that are firing right now.
 */
export function DeviceStatusBadge({ device, className }: { device: ManagedDevice; className?: string }) {
  const [open, setOpen] = useState(false);
  const status = deviceStatus(device);
  const alerting = device.reachability === "online" && device.counts.incidentsFiring > 0;
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={`${status.label}. Show why`}
          className="cursor-help rounded-md focus-visible:outline-2 focus-visible:outline-ring"
          // The badge sits inside clickable table rows and cards: don't open the device.
          onClick={(e) => e.stopPropagation()}
          onKeyDown={(e) => e.stopPropagation()}
        >
          <Badge variant={variantOf[status.tone]} className={className}>
            <StatusDot status={status} />
            {status.label}
          </Badge>
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-80 p-3 text-sm" onClick={(e) => e.stopPropagation()}>
        <div className="mb-1 font-semibold">Why “{status.label}”?</div>
        <p className="text-muted-foreground">{status.reason}</p>
        {alerting && open ? <FiringAlerts deviceId={device.id} /> : null}
      </PopoverContent>
    </Popover>
  );
}

function FiringAlerts({ deviceId }: { deviceId: string }) {
  const q = useIncidents(deviceId);
  if (q.isPending) return <p className="mt-2 text-xs text-muted-foreground">Loading alerts…</p>;
  if (q.isError)
    return <p className="mt-2 text-xs text-destructive">Couldn't load alerts: {q.error.message}</p>;
  const rules = new Map(q.data.rules.map((r) => [r.rule.id, r.rule]));
  const firing = [...q.data.firing].sort(
    (a, b) => Number(b.severity === "critical") - Number(a.severity === "critical") || a.since - b.since,
  );
  if (!firing.length)
    return <p className="mt-2 text-xs text-muted-foreground">The alerts have just resolved.</p>;
  return (
    <>
      <ul className="mt-3 flex max-h-64 flex-col gap-2.5 overflow-y-auto">
        {firing.map((x) => {
          const rule = rules.get(x.rule);
          return (
            <li key={x.id} className="flex flex-col gap-0.5">
              <div className="flex items-start justify-between gap-2">
                <span className="font-medium">{x.message}</span>
                <ToneBadge tone={x.severity === "critical" ? "destructive" : "warning"}>
                  {x.severity}
                </ToneBadge>
              </div>
              <span className="text-xs text-muted-foreground">
                {rule?.name ?? x.rule}
                {x.subject ? ` · ${x.subject}` : ""} · since {relativeAge(x.since * 1000)}
              </span>
              {rule?.description ? (
                <span className="text-xs text-muted-foreground">{rule.description}</span>
              ) : null}
            </li>
          );
        })}
      </ul>
      <Link
        to="/fleet/alerts"
        className="mt-3 inline-block text-xs text-primary underline-offset-2 hover:underline"
      >
        All alerts and history
      </Link>
    </>
  );
}

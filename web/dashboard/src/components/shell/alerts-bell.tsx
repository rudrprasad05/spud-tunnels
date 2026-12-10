import { Link } from "react-router";
import { Bell } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { useFleetIncidents } from "@/lib/queries";
import { devicePath } from "@/lib/nav";

export function AlertsBell() {
  const { firing } = useFleetIncidents();
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={`Alerts: ${firing.length} active`}
          className="relative grid size-10 place-items-center rounded-md hover:bg-muted"
        >
          <Bell className="size-[18px]" aria-hidden />
          {firing.length > 0 ? (
            <span className="figures absolute right-1 top-1 grid min-w-4 place-items-center rounded-full bg-primary px-1 text-[10px] leading-4 text-primary-foreground">
              {firing.length}
            </span>
          ) : null}
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80">
        <div className="flex flex-col gap-2 p-3">
          {firing.length === 0 ? (
            <p className="py-3 text-center text-[13px] text-muted-foreground">No active alerts.</p>
          ) : null}
          <ul className="flex max-h-80 flex-col gap-2 overflow-y-auto">
            {firing.slice(0, 20).map((a) => (
              <li key={`${a.deviceId}-${a.id}`} className="rounded-md border p-2.5">
                <div className="flex items-center justify-between gap-2">
                  <Link to={devicePath(a.deviceId)} className="text-[13px] font-semibold hover:underline">
                    {a.deviceName}
                  </Link>
                  <ToneBadge tone={a.severity === "critical" ? "destructive" : "warning"}>
                    {a.severity === "critical" ? "Critical" : "Warning"}
                  </ToneBadge>
                </div>
                <p className="text-xs text-muted-foreground">{a.message}</p>
                <p className="text-[11px] text-muted-foreground">
                  since <RelTime value={a.since * 1000} />
                </p>
              </li>
            ))}
          </ul>
          <Link
            to="/fleet/alerts"
            className="min-h-10 py-2 text-center text-[13px] font-medium text-primary hover:underline"
          >
            View all alerts
          </Link>
        </div>
      </PopoverContent>
    </Popover>
  );
}

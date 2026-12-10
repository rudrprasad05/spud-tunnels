import { Link } from "react-router";
import { Bell } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { DummyBanner } from "@/components/kana/dummy";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { getAlerts } from "@/lib/api";
import { useFixture } from "@/lib/queries";

export function AlertsBell() {
  const { data } = useFixture(["alerts"], getAlerts);
  const active = (data ?? []).filter((a) => !a.muted);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={`Alerts: ${active.length} active`}
          className="relative grid size-10 place-items-center rounded-md hover:bg-muted"
        >
          <Bell className="size-[18px]" aria-hidden />
          {active.length > 0 ? (
            <span className="figures absolute right-1 top-1 grid min-w-4 place-items-center rounded-full bg-primary px-1 text-[10px] leading-4 text-primary-foreground">
              {active.length}
            </span>
          ) : null}
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80">
        <div className="flex flex-col gap-2 p-3">
          <DummyBanner />
          {active.length === 0 ? (
            <p className="py-3 text-center text-[13px] text-muted-foreground">No active alerts.</p>
          ) : null}
          <ul className="flex flex-col gap-2">
            {active.map((a) => (
              <li key={a.id} className="rounded-md border p-2.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[13px] font-semibold">{a.deviceName}</span>
                  <ToneBadge tone={a.severity === "critical" ? "destructive" : "warning"}>
                    {a.severity === "critical" ? "Critical" : "Warning"}
                  </ToneBadge>
                </div>
                <p className="text-xs text-muted-foreground">{a.message}</p>
                <p className="text-[11px] text-muted-foreground">
                  since <RelTime value={a.since} />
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

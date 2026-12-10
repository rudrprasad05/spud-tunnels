import type { LucideIcon } from "lucide-react";
import {
  Activity,
  BellRing,
  Boxes,
  Cpu,
  Gauge,
  HardDrive,
  HeartPulse,
  Link2,
  MemoryStick,
  Network,
  RefreshCw,
  ScrollText,
  Thermometer,
  Timer,
} from "lucide-react";
import { Link } from "react-router";
import { EmptyState, LoadingRows } from "@/components/kana/page";
import { LineChart } from "@/components/kana/line-chart";
import { RelTime } from "@/components/kana/time";
import {
  getAlerts,
  getDockerContainers,
  getServiceLinks,
  getServices,
  getUpdates,
  type DeviceTelemetry,
  type ManagedDevice,
  type MetricHistory,
} from "@/lib/api";
import { formatBytes, formatPercent, formatUptime } from "@/lib/format";
import { hasData, primaryStorage, primaryTemperature, seriesOf } from "@/lib/metrics";
import { useFixture, useLogs } from "@/lib/queries";
import { devicePath } from "@/lib/nav";
import { ToneBadge } from "@/components/kana/status";

export type WidgetCtx = {
  device: ManagedDevice;
  telemetry?: DeviceTelemetry;
  telemetryPending: boolean;
  history?: MetricHistory;
  historyPending: boolean;
};
export type WidgetDef = {
  type: string;
  label: string;
  description: string;
  icon: LucideIcon;
  span: number;
  rows: number;
  dummy?: boolean;
  Body: React.FC<{ ctx: WidgetCtx }>;
};

const Big = ({ value, hint }: { value: React.ReactNode; hint?: React.ReactNode }) => (
  <div className="flex h-full flex-col justify-center gap-1">
    <div className="figures text-[28px] leading-9">{value}</div>
    {hint ? <div className="text-xs text-muted-foreground">{hint}</div> : null}
  </div>
);
const NoTelemetry = () => (
  <EmptyState
    title="No telemetry reported yet"
    description="This device hasn't sent metrics. Nothing is shown rather than a zero."
    className="h-full py-4"
  />
);

function ChartBody({
  ctx,
  pick,
  label,
  unit,
  domain,
  empty,
}: {
  ctx: WidgetCtx;
  pick: Parameters<typeof seriesOf>[1];
  label: string;
  unit: string;
  domain?: [number, number];
  empty: string;
}) {
  if (ctx.historyPending) return <LoadingRows rows={3} />;
  const s = seriesOf(ctx.history, pick);
  if (!hasData(s))
    return (
      <EmptyState
        title={empty}
        description="Historical telemetry has no samples for this range."
        className="h-full py-4"
      />
    );
  return (
    <LineChart
      label={label}
      times={s.times}
      series={[{ label, values: s.values }]}
      unit={unit}
      domain={domain}
      height={170}
    />
  );
}

function DockerSummary({ ctx }: { ctx: WidgetCtx }) {
  const q = useFixture(["docker", ctx.device.id], () => getDockerContainers(ctx.device.id));
  const c = q.data ?? [];
  const bad = c.filter((x) => x.state !== "running");
  return (
    <Big
      value={
        <>
          {c.length - bad.length}
          <span className="text-muted-foreground">/{c.length}</span>
        </>
      }
      hint={
        bad.length
          ? `${bad.length} not running: ${bad.map((b) => b.name).join(", ")}`
          : "All containers running"
      }
    />
  );
}
function ChecksSummary({ ctx }: { ctx: WidgetCtx }) {
  const q = useFixture(["services", ctx.device.id], () => getServices(ctx.device.id));
  const s = q.data ?? [];
  const bad = s.filter((x) => x.state === "failed" || x.state === "failing");
  return (
    <Big
      value={
        <>
          {s.length - bad.length}
          <span className="text-muted-foreground">/{s.length}</span>
        </>
      }
      hint={bad.length ? `${bad.length} failing: ${bad.map((b) => b.name).join(", ")}` : "All passing"}
    />
  );
}
function UpdatesSummary({ ctx }: { ctx: WidgetCtx }) {
  const q = useFixture(["updates", ctx.device.id], () => getUpdates(ctx.device.id));
  const u = q.data ?? [];
  return (
    <Big
      value={u.filter((x) => x.status !== "ok").length}
      hint={u.some((x) => x.rebootRequired) ? "Reboot required after install" : "No reboot needed"}
    />
  );
}
function AlertsSummary({ ctx }: { ctx: WidgetCtx }) {
  const q = useFixture(["alerts"], getAlerts);
  const a = (q.data ?? []).filter((x) => x.deviceName === ctx.device.name && !x.muted);
  return a.length === 0 ? (
    <Big value={0} hint="No active alerts for this device" />
  ) : (
    <ul className="flex flex-col gap-2">
      {a.map((x) => (
        <li key={x.id} className="flex items-center justify-between gap-2 text-[13px]">
          <span className="truncate">{x.rule}</span>
          <ToneBadge tone={x.severity === "critical" ? "destructive" : "warning"}>{x.severity}</ToneBadge>
        </li>
      ))}
    </ul>
  );
}
function LinksWidget({ ctx }: { ctx: WidgetCtx }) {
  const q = useFixture(["links", ctx.device.id], () => getServiceLinks(ctx.device.id));
  return (
    <ul className="flex flex-col gap-1.5">
      {(q.data ?? []).map((l) => (
        <li key={l.id} className="leader text-[13px]">
          <span>{l.label}</span>
          <span className="figures">:{l.port}</span>
        </li>
      ))}
    </ul>
  );
}
function LogsTail({ ctx }: { ctx: WidgetCtx }) {
  const q = useLogs(ctx.device.id, { source: "agent", limit: 6, search: "" });
  if (q.isPending) return <LoadingRows rows={3} />;
  if (q.isError)
    return <EmptyState title="Logs unavailable" description={q.error.message} className="h-full py-4" />;
  if (!q.data?.length) return <EmptyState title="No log lines" className="h-full py-4" />;
  return (
    <>
      <ul className="figures flex flex-col gap-1 text-[11px] leading-4">
        {q.data.slice(-6).map((e, i) => (
          <li key={i} className="truncate">
            <span className="text-muted-foreground">
              {new Date(e.timestamp).toLocaleTimeString(undefined, { hour12: false })}
            </span>{" "}
            {e.message}
          </li>
        ))}
      </ul>
      <Link
        to={devicePath(ctx.device.id, "logs")}
        className="mt-2 inline-block text-[13px] font-medium text-primary hover:underline"
      >
        Open logs
      </Link>
    </>
  );
}

export const CATALOG: WidgetDef[] = [
  {
    type: "cpu-now",
    label: "CPU now",
    description: "Current CPU usage and frequency",
    icon: Cpu,
    span: 3,
    rows: 1,
    Body: ({ ctx }) =>
      ctx.telemetry ? (
        <Big
          value={formatPercent(ctx.telemetry.cpu.usagePercent)}
          hint={
            ctx.telemetry.cpu.currentFrequencyMHz
              ? `${(ctx.telemetry.cpu.currentFrequencyMHz / 1000).toFixed(2)} GHz · ${ctx.telemetry.cpu.logicalCores} cores`
              : `${ctx.telemetry.cpu.logicalCores} cores`
          }
        />
      ) : ctx.telemetryPending ? (
        <LoadingRows rows={1} />
      ) : (
        <NoTelemetry />
      ),
  },
  {
    type: "memory-now",
    label: "Memory now",
    description: "Used and total memory",
    icon: MemoryStick,
    span: 3,
    rows: 1,
    Body: ({ ctx }) =>
      ctx.telemetry ? (
        <Big
          value={formatPercent(ctx.telemetry.memory.usagePercent)}
          hint={`${formatBytes(ctx.telemetry.memory.usedBytes)} of ${formatBytes(ctx.telemetry.memory.totalBytes)}`}
        />
      ) : ctx.telemetryPending ? (
        <LoadingRows rows={1} />
      ) : (
        <NoTelemetry />
      ),
  },
  {
    type: "storage-now",
    label: "Storage now",
    description: "Primary volume usage",
    icon: HardDrive,
    span: 3,
    rows: 1,
    Body: ({ ctx }) => {
      const v = primaryStorage(ctx.telemetry);
      return v ? (
        <Big
          value={formatPercent(v.usagePercent)}
          hint={`${formatBytes(v.usedBytes)} of ${formatBytes(v.totalBytes)} · ${v.mountPoint}`}
        />
      ) : ctx.telemetryPending ? (
        <LoadingRows rows={1} />
      ) : (
        <NoTelemetry />
      );
    },
  },
  {
    type: "uptime",
    label: "Uptime",
    description: "Time since last boot",
    icon: Timer,
    span: 3,
    rows: 1,
    Body: ({ ctx }) =>
      ctx.device.uptimeSeconds != null ? (
        <Big
          value={formatUptime(ctx.device.uptimeSeconds)}
          hint={
            ctx.telemetry?.bootTime ? (
              <>
                booted <RelTime value={ctx.telemetry.bootTime} />
              </>
            ) : undefined
          }
        />
      ) : (
        <NoTelemetry />
      ),
  },
  {
    type: "temperature",
    label: "Temperature",
    description: "CPU temperature, if the device has a sensor",
    icon: Thermometer,
    span: 3,
    rows: 1,
    Body: ({ ctx }) => {
      const t = primaryTemperature(ctx.telemetry);
      return t ? (
        <Big value={`${t.valueCelsius.toFixed(0)} °C`} hint={t.name} />
      ) : ctx.telemetryPending ? (
        <LoadingRows rows={1} />
      ) : (
        <EmptyState
          title="Unsupported"
          description={`No temperature sensor on ${ctx.device.os ?? "this device"}.`}
          className="h-full py-3"
        />
      );
    },
  },
  {
    type: "cpu-chart",
    label: "CPU history",
    description: "CPU usage over 24 hours",
    icon: Activity,
    span: 6,
    rows: 2,
    Body: ({ ctx }) => (
      <ChartBody
        ctx={ctx}
        pick={(p) => p.cpuUsagePercent}
        label="CPU usage"
        unit="%"
        domain={[0, 100]}
        empty="No CPU history"
      />
    ),
  },
  {
    type: "memory-chart",
    label: "Memory history",
    description: "Memory usage over 24 hours",
    icon: Gauge,
    span: 6,
    rows: 2,
    Body: ({ ctx }) => (
      <ChartBody
        ctx={ctx}
        pick={(p) => p.memoryUsagePercent}
        label="Memory usage"
        unit="%"
        domain={[0, 100]}
        empty="No memory history"
      />
    ),
  },
  {
    type: "storage-chart",
    label: "Storage history",
    description: "Primary volume usage over 24 hours",
    icon: HardDrive,
    span: 6,
    rows: 2,
    Body: ({ ctx }) => (
      <ChartBody
        ctx={ctx}
        pick={(p) => p.storageUsagePercent}
        label="Storage usage"
        unit="%"
        domain={[0, 100]}
        empty="No storage history"
      />
    ),
  },
  {
    type: "network",
    label: "Network",
    description: "Interfaces and traffic counters",
    icon: Network,
    span: 6,
    rows: 2,
    Body: ({ ctx }) =>
      ctx.telemetry?.network?.length ? (
        <ul className="flex flex-col gap-2">
          {ctx.telemetry.network.slice(0, 5).map((n) => (
            <li key={n.name} className="leader text-[13px]">
              <span>
                {n.name} <span className="text-muted-foreground">{n.state}</span>
              </span>
              <span className="figures text-xs">
                ↓{formatBytes(n.receivedBytes)} ↑{formatBytes(n.transmittedBytes)}
              </span>
            </li>
          ))}
        </ul>
      ) : ctx.telemetryPending ? (
        <LoadingRows rows={3} />
      ) : (
        <NoTelemetry />
      ),
  },
  {
    type: "logs-tail",
    label: "Recent logs",
    description: "Latest agent log lines",
    icon: ScrollText,
    span: 6,
    rows: 2,
    Body: LogsTail,
  },
  {
    type: "docker-summary",
    label: "Docker",
    description: "Running vs total containers",
    icon: Boxes,
    span: 3,
    rows: 2,
    dummy: true,
    Body: DockerSummary,
  },
  {
    type: "checks-summary",
    label: "Services & checks",
    description: "Passing vs total checks",
    icon: HeartPulse,
    span: 3,
    rows: 2,
    dummy: true,
    Body: ChecksSummary,
  },
  {
    type: "updates-summary",
    label: "Updates",
    description: "Pending updates",
    icon: RefreshCw,
    span: 3,
    rows: 1,
    dummy: true,
    Body: UpdatesSummary,
  },
  {
    type: "alerts-summary",
    label: "Active alerts",
    description: "Alerts for this device",
    icon: BellRing,
    span: 3,
    rows: 2,
    dummy: true,
    Body: AlertsSummary,
  },
  {
    type: "links",
    label: "Service links",
    description: "Shortcuts to this device's services",
    icon: Link2,
    span: 3,
    rows: 2,
    dummy: true,
    Body: LinksWidget,
  },
];
export const widgetDef = (type: string) => CATALOG.find((w) => w.type === type);

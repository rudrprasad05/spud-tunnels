import type { LucideIcon } from "lucide-react";
import {
  Activity,
  BatteryMedium,
  BellRing,
  Boxes,
  CalendarClock,
  Cpu,
  Gauge,
  HardDrive,
  HeartPulse,
  Link2,
  ListTree,
  MemoryStick,
  Network,
  Plug,
  RefreshCw,
  ScrollText,
  ShieldAlert,
  StickyNote,
  Thermometer,
  Timer,
  TrendingUp,
  TriangleAlert,
  Waves,
  Stethoscope,
  ArrowUpDown,
} from "lucide-react";
import { Link } from "react-router";
import { EmptyState, LoadingRows } from "@/components/kana/page";
import { LineChart } from "@/components/kana/line-chart";
import { RelTime } from "@/components/kana/time";
import { ToneBadge } from "@/components/kana/status";
import type { DeviceTelemetry, ManagedDevice, MetricHistory } from "@/lib/api";
import { formatBytes, formatDuration, formatPercent, formatRate, formatUptime, fromUnix } from "@/lib/format";
import { hasData, primaryStorage, primaryTemperature, seriesOf, sumSeries } from "@/lib/metrics";
import {
  useBattery,
  useDocker,
  useIncidents,
  useLinks,
  useNetwork,
  useNotes,
  useOsStatus,
  useProcesses,
  useSecurity,
  useSeries,
  useServices,
  useStorage,
  useUptime,
  useLogs,
} from "@/lib/queries";
import { devicePath } from "@/lib/nav";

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
  /** The opt-in that feeds this widget; when off the widget says so instead of showing nothing. */
  optin?: string;
  /** Collector name; when it reports "unsupported" the widget says so (WID-007). */
  collector?: string;
  Body: React.FC<{ ctx: WidgetCtx }>;
};

const Big = ({ value, hint }: { value: React.ReactNode; hint?: React.ReactNode }) => (
  <div className="flex h-full flex-col justify-center gap-1">
    <div className="figures text-[28px] leading-9">{value}</div>
    {hint ? <div className="text-xs text-muted-foreground">{hint}</div> : null}
  </div>
);
const Empty = ({ title, description }: { title: string; description?: string }) => (
  <EmptyState title={title} description={description} className="h-full py-4" />
);
const NoTelemetry = () => (
  <Empty title="No telemetry yet" description="Nothing is shown rather than a zero." />
);
const More = ({ ctx, page, label }: { ctx: WidgetCtx; page: string; label: string }) => (
  <Link
    to={devicePath(ctx.device.id, page)}
    className="mt-2 inline-block text-[13px] font-medium text-primary hover:underline"
  >
    {label}
  </Link>
);
function Q<T>({
  q,
  children,
}: {
  q: { data: T | undefined; isPending: boolean; isError: boolean; error: Error | null };
  children: (d: T) => React.ReactNode;
}) {
  if (q.data !== undefined) return <>{children(q.data)}</>;
  if (q.isPending) return <LoadingRows rows={2} />;
  return <Empty title="Unavailable" description={q.error?.message} />;
}
type Coll = { state: string; reason?: string };
const gate = (c: Coll | undefined) =>
  c && c.state !== "supported" && c.state !== "error" ? (
    <Empty title={c.state === "disabled" ? "Off" : "Unavailable"} description={c.reason} />
  ) : null;

/** Renders the widget, or the off / unsupported state for its data source. */
export function WidgetBody({ def, ctx }: { def: WidgetDef; ctx: WidgetCtx }) {
  const d = ctx.device;
  if (def.optin && !d.optins[def.optin])
    return (
      <EmptyState
        title="Collection is off"
        description="Turn this source on in the device's Settings to fill this widget."
        className="h-full py-4"
        action={
          <Link
            to={devicePath(d.id, "settings")}
            className="text-[13px] font-medium text-primary hover:underline"
          >
            Open settings
          </Link>
        }
      />
    );
  if (def.collector && d.collectors[def.collector] === "unsupported")
    return (
      <Empty title="Not available here" description={`${d.os ?? "This system"} doesn't provide this data.`} />
    );
  return <def.Body ctx={ctx} />;
}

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
  if (!hasData(s)) return <Empty title={empty} description="No samples collected for this range yet." />;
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

function Docker({ ctx }: { ctx: WidgetCtx }) {
  const q = useDocker(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        if (!r.docker?.available)
          return <Empty title="Docker isn't reachable" description={r.docker?.reason} />;
        const c = r.docker.containers;
        const bad = c.filter((x) => x.state !== "running");
        return (
          <>
            <Big
              value={
                <>
                  {c.length - bad.length}
                  <span className="text-muted-foreground">/{c.length}</span>
                </>
              }
              hint={
                bad.length
                  ? `${bad.length} not running: ${bad
                      .slice(0, 3)
                      .map((b) => b.name)
                      .join(", ")}`
                  : "All containers running"
              }
            />
          </>
        );
      }}
    </Q>
  );
}
function Checks({ ctx }: { ctx: WidgetCtx }) {
  const q = useServices(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        if (r.checks.length === 0)
          return (
            <Empty title="No checks yet" description="Add an HTTP, TCP or TLS check on the Services page." />
          );
        const bad = r.checks.filter((c) => c.result?.state === "failing" || c.result?.state === "warning");
        return (
          <>
            <Big
              value={
                <>
                  {r.checks.length - bad.length}
                  <span className="text-muted-foreground">/{r.checks.length}</span>
                </>
              }
              hint={
                bad.length
                  ? `${bad.length} need attention: ${bad
                      .slice(0, 3)
                      .map((b) => b.check.name)
                      .join(", ")}`
                  : "All passing"
              }
            />
            <More ctx={ctx} page="services" label="Open services" />
          </>
        );
      }}
    </Q>
  );
}
function FailedUnits({ ctx }: { ctx: WidgetCtx }) {
  const q = useServices(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        const bad = (r.units ?? []).filter((u) => u.failed);
        return bad.length === 0 ? (
          <Big value={0} hint="No failed units" />
        ) : (
          <ul className="flex flex-col gap-1.5">
            {bad.slice(0, 6).map((u) => (
              <li key={u.name} className="flex items-center justify-between gap-2 text-[13px]">
                <span className="truncate">{u.name}</span>
                <ToneBadge tone="destructive">{u.sub || "failed"}</ToneBadge>
              </li>
            ))}
          </ul>
        );
      }}
    </Q>
  );
}
function Timers({ ctx }: { ctx: WidgetCtx }) {
  const q = useServices(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        const t = (r.timers ?? [])
          .filter((x) => x.next)
          .sort((a, b) => (a.next ?? 0) - (b.next ?? 0))
          .slice(0, 6);
        return t.length === 0 ? (
          <Empty title="No scheduled timers" />
        ) : (
          <ul className="flex flex-col gap-1.5">
            {t.map((x) => (
              <li key={x.name} className="leader text-[13px]">
                <span className="truncate">{x.name}</span>
                <RelTime value={fromUnix(x.next)} />
              </li>
            ))}
          </ul>
        );
      }}
    </Q>
  );
}
function UpdatesSummary({ ctx }: { ctx: WidgetCtx }) {
  const q = useOsStatus(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        const s = r.status;
        if (!s || s.pendingUpdates == null)
          return <Empty title="Unknown" description={s?.packagesNote ?? "No package data yet."} />;
        return (
          <Big
            value={s.pendingUpdates}
            hint={
              s.rebootRequired
                ? "Reboot required"
                : s.securityUpdates
                  ? `${s.securityUpdates} security`
                  : "No reboot needed"
            }
          />
        );
      }}
    </Q>
  );
}
function AlertsSummary({ ctx }: { ctx: WidgetCtx }) {
  const q = useIncidents(ctx.device.id);
  return (
    <Q q={q}>
      {(r) =>
        r.firing.length === 0 ? (
          <Big value={0} hint="No active alerts for this device" />
        ) : (
          <ul className="flex flex-col gap-2">
            {r.firing.slice(0, 5).map((x) => (
              <li key={x.id} className="flex items-center justify-between gap-2 text-[13px]">
                <span className="truncate">{x.message}</span>
                <ToneBadge tone={x.severity === "critical" ? "destructive" : "warning"}>
                  {x.severity}
                </ToneBadge>
              </li>
            ))}
          </ul>
        )
      }
    </Q>
  );
}
function LinksWidget({ ctx }: { ctx: WidgetCtx }) {
  const q = useLinks(ctx.device.id);
  return (
    <Q q={q}>
      {(r) =>
        r.links.length === 0 ? (
          <Empty title="No links yet" description="Add shortcuts on the Links page." />
        ) : (
          <ul className="flex flex-col gap-1.5">
            {r.links.slice(0, 8).map((l) => (
              <li key={l.id} className="leader text-[13px]">
                <span>{l.label}</span>
                <span className="figures">:{l.port}</span>
              </li>
            ))}
          </ul>
        )
      }
    </Q>
  );
}
function LogsTail({ ctx }: { ctx: WidgetCtx }) {
  const q = useLogs(ctx.device.id, {
    source: "all",
    level: "",
    search: "",
    unit: "",
    container: "",
    range: "1h",
    limit: 6,
  });
  return (
    <Q q={q}>
      {(r) => {
        if (!r.entries.length)
          return (
            <Empty
              title="No log lines"
              description="Nothing logged in the last hour from the enabled sources."
            />
          );
        return (
          <>
            <ul className="figures flex flex-col gap-1 text-[11px] leading-4">
              {[...r.entries].reverse().map((e, i) => (
                <li key={i} className="truncate">
                  <span className="text-muted-foreground">
                    {new Date(e.timestamp).toLocaleTimeString(undefined, { hour12: false })}
                  </span>{" "}
                  {e.message}
                </li>
              ))}
            </ul>
            <More ctx={ctx} page="logs" label="Open logs" />
          </>
        );
      }}
    </Q>
  );
}
function Processes({ ctx }: { ctx: WidgetCtx }) {
  const q = useProcesses(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        const p = r.processes;
        if (!p) return <NoTelemetry />;
        return (
          <>
            <ul className="flex flex-col gap-1.5">
              {p.topCpu.slice(0, 5).map((x) => (
                <li key={x.pid} className="leader text-[13px]">
                  <span className="truncate">{x.name}</span>
                  <span className="figures">
                    {p.cpuKnown ? formatPercent(x.cpuPercent) : formatBytes(x.memoryBytes)}
                  </span>
                </li>
              ))}
            </ul>
            <More ctx={ctx} page="processes" label="All processes" />
          </>
        );
      }}
    </Q>
  );
}
function DiskHealthW({ ctx }: { ctx: WidgetCtx }) {
  const q = useStorage(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.health);
        if (g) return g;
        const d = r.disks ?? [];
        if (!d.length) return <Empty title="No disks reported" />;
        return (
          <ul className="flex flex-col gap-1.5">
            {d.slice(0, 5).map((x) => (
              <li key={x.device} className="flex items-center justify-between gap-2 text-[13px]">
                <span className="truncate">{x.model ?? x.device}</span>
                {!x.supported ? (
                  <ToneBadge tone="muted">n/a</ToneBadge>
                ) : x.passed === false ? (
                  <ToneBadge tone="destructive">Failing</ToneBadge>
                ) : (
                  <ToneBadge tone="success">Healthy</ToneBadge>
                )}
              </li>
            ))}
          </ul>
        );
      }}
    </Q>
  );
}
function ForecastW({ ctx }: { ctx: WidgetCtx }) {
  const q = useStorage(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const f = r.forecast?.find((x) => x.mount === "/") ?? r.forecast?.[0];
        if (!f) return <NoTelemetry />;
        if (f.state === "insufficient_history")
          return (
            <Big value="—" hint={`Needs about 24 h of history (${Math.round(f.historyHours)} h so far)`} />
          );
        if (f.state === "not_filling") return <Big value="Stable" hint={`${f.mount} isn't filling`} />;
        return (
          <Big
            value={f.daysUntilFull != null ? `${Math.round(f.daysUntilFull)} days` : "—"}
            hint={`until ${f.mount} is full at ${formatBytes(f.slopeBytesPerDay)}/day`}
          />
        );
      }}
    </Q>
  );
}
function ThroughputW({ ctx }: { ctx: WidgetCtx }) {
  const q = useSeries(ctx.device.id, ["net.rx_rate", "net.tx_rate"], "1h");
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        const rx = sumSeries(r.series, "net.rx_rate");
        const tx = sumSeries(r.series, "net.tx_rate");
        if (!rx.times.length) return <Empty title="Collecting…" description="Rates need two samples." />;
        return (
          <LineChart
            label="Network throughput"
            times={rx.times}
            series={[
              { label: "Download", values: rx.values },
              { label: "Upload", values: tx.values },
            ]}
            unit="B/s"
            height={170}
          />
        );
      }}
    </Q>
  );
}
function PortsW({ ctx }: { ctx: WidgetCtx }) {
  const q = useNetwork(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.ports);
        if (g) return g;
        const l = r.listeners ?? [];
        const open = l.filter((x) => x.allInterfaces);
        return (
          <>
            <Big
              value={l.length}
              hint={
                open.length ? `${open.length} listening on all interfaces` : "None exposed on all interfaces"
              }
            />
            <More ctx={ctx} page="network" label="Open network" />
          </>
        );
      }}
    </Q>
  );
}
function BatteryW({ ctx }: { ctx: WidgetCtx }) {
  const q = useBattery(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        const b = r.battery;
        if (!b?.present) return <Empty title="No battery" />;
        return (
          <Big
            value={formatPercent(b.chargePercent)}
            hint={[b.status, b.healthPercent != null ? `health ${b.healthPercent.toFixed(0)}%` : null]
              .filter(Boolean)
              .join(" · ")}
          />
        );
      }}
    </Q>
  );
}
function SecurityW({ ctx }: { ctx: WidgetCtx }) {
  const q = useSecurity(ctx.device.id);
  return (
    <Q q={q}>
      {(r) => {
        const g = gate(r.collection);
        if (g) return g;
        const f = (r.summary?.failures24h ?? []).reduce((a, x) => a + x.count, 0);
        return (
          <>
            <Big value={f} hint="failed sign-ins in 24 h" />
            <More ctx={ctx} page="security" label="Open security" />
          </>
        );
      }}
    </Q>
  );
}
function NotesW({ ctx }: { ctx: WidgetCtx }) {
  const q = useNotes(ctx.device.id);
  return (
    <Q q={q}>
      {(r) =>
        r.text ? (
          <>
            <p className="line-clamp-6 whitespace-pre-wrap text-[13px]">{r.text}</p>
            <More ctx={ctx} page="notes" label="Edit notes" />
          </>
        ) : (
          <Empty title="No notes yet" description="Write maintenance notes on the Notes page." />
        )
      }
    </Q>
  );
}
function LoadW({ ctx }: { ctx: WidgetCtx }) {
  const l = ctx.telemetry?.load;
  const psi = ctx.telemetry?.pressure?.find((p) => p.resource === "cpu" && p.kind === "some");
  if (!l)
    return ctx.telemetryPending ? (
      <LoadingRows rows={1} />
    ) : (
      <Empty title="Not available" description="Load average isn't reported on this system." />
    );
  return (
    <Big
      value={`${l.one.toFixed(2)}`}
      hint={`5 min ${l.five.toFixed(2)} · 15 min ${l.fifteen.toFixed(2)}${psi ? ` · CPU pressure ${psi.avg10.toFixed(1)}%` : ""}`}
    />
  );
}
function UptimeHistoryW({ ctx }: { ctx: WidgetCtx }) {
  const q = useUptime(ctx.device.id, "7d");
  return (
    <Q q={q}>
      {(r) => (
        <Big
          value={r.availabilityPercent == null ? "—" : `${r.availabilityPercent.toFixed(2)}%`}
          hint={`${r.boots.length} boot${r.boots.length === 1 ? "" : "s"} and ${r.outages.length} outage${r.outages.length === 1 ? "" : "s"} in 7 days`}
        />
      )}
    </Q>
  );
}

const needTelemetry = (ctx: WidgetCtx, render: (t: DeviceTelemetry) => React.ReactNode) =>
  ctx.telemetry ? render(ctx.telemetry) : ctx.telemetryPending ? <LoadingRows rows={1} /> : <NoTelemetry />;

export const CATALOG: WidgetDef[] = [
  {
    type: "cpu-now",
    label: "CPU now",
    description: "Current CPU usage and frequency",
    icon: Cpu,
    span: 3,
    rows: 1,
    optin: "metrics",
    Body: ({ ctx }) =>
      needTelemetry(ctx, (t) => (
        <Big
          value={formatPercent(t.cpu.usagePercent)}
          hint={
            t.cpu.currentFrequencyMHz
              ? `${(t.cpu.currentFrequencyMHz / 1000).toFixed(2)} GHz · ${t.cpu.logicalCores} cores`
              : `${t.cpu.logicalCores} cores`
          }
        />
      )),
  },
  {
    type: "memory-now",
    label: "Memory now",
    description: "Used and total memory",
    icon: MemoryStick,
    span: 3,
    rows: 1,
    optin: "metrics",
    Body: ({ ctx }) =>
      needTelemetry(ctx, (t) => (
        <Big
          value={formatPercent(t.memory.usagePercent)}
          hint={`${formatBytes(t.memory.usedBytes)} of ${formatBytes(t.memory.totalBytes)}`}
        />
      )),
  },
  {
    type: "storage-now",
    label: "Storage now",
    description: "Primary volume usage",
    icon: HardDrive,
    span: 3,
    rows: 1,
    optin: "metrics",
    Body: ({ ctx }) =>
      needTelemetry(ctx, (t) => {
        const v = primaryStorage(t);
        return v ? (
          <Big
            value={formatPercent(v.usagePercent)}
            hint={`${formatBytes(v.usedBytes)} of ${formatBytes(v.totalBytes)} · ${v.mountPoint}`}
          />
        ) : (
          <NoTelemetry />
        );
      }),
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
            ctx.device.bootTime ? (
              <>
                booted <RelTime value={ctx.device.bootTime * 1000} />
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
    optin: "metrics",
    Body: ({ ctx }) =>
      needTelemetry(ctx, (t) => {
        const s = primaryTemperature(t);
        return s ? (
          <Big value={`${s.valueCelsius.toFixed(0)} °C`} hint={s.name} />
        ) : (
          <Empty
            title="No sensor"
            description={`${ctx.device.os ?? "This device"} reports no temperature sensor.`}
          />
        );
      }),
  },
  {
    type: "cpu-chart",
    label: "CPU history",
    description: "CPU usage over 24 hours",
    icon: Activity,
    span: 6,
    rows: 2,
    optin: "metrics",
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
    optin: "metrics",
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
    optin: "metrics",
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
    optin: "metrics",
    Body: ({ ctx }) =>
      needTelemetry(ctx, (t) => (
        <ul className="flex flex-col gap-2">
          {t.network.slice(0, 5).map((n) => (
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
      )),
  },
  {
    type: "logs-tail",
    label: "Recent logs",
    description: "Latest lines from enabled log sources",
    icon: ScrollText,
    span: 6,
    rows: 2,
    optin: "logs",
    Body: LogsTail,
  },
  {
    type: "docker-summary",
    label: "Docker",
    description: "Running vs total containers",
    icon: Boxes,
    span: 3,
    rows: 2,
    optin: "docker",
    Body: Docker,
  },
  {
    type: "checks-summary",
    label: "Checks",
    description: "Passing vs total checks",
    icon: HeartPulse,
    span: 3,
    rows: 2,
    optin: "services",
    Body: Checks,
  },
  {
    type: "updates-summary",
    label: "OS updates",
    description: "Pending package updates",
    icon: RefreshCw,
    span: 3,
    rows: 1,
    optin: "os_updates",
    Body: UpdatesSummary,
  },
  {
    type: "alerts-summary",
    label: "Active alerts",
    description: "Alerts for this device",
    icon: BellRing,
    span: 3,
    rows: 2,
    Body: AlertsSummary,
  },
  {
    type: "links",
    label: "Service links",
    description: "Shortcuts to this device's services",
    icon: Link2,
    span: 3,
    rows: 2,
    Body: LinksWidget,
  },
  {
    type: "uptime-history",
    label: "Availability",
    description: "Uptime over 7 days from boots and observed outages",
    icon: Stethoscope,
    span: 3,
    rows: 1,
    Body: UptimeHistoryW,
  },
  {
    type: "processes",
    label: "Top processes",
    description: "Busiest processes right now",
    icon: ListTree,
    span: 3,
    rows: 2,
    optin: "processes",
    Body: Processes,
  },
  {
    type: "disk-health",
    label: "Disk health",
    description: "SMART status per disk",
    icon: HardDrive,
    span: 3,
    rows: 2,
    optin: "disk_health",
    collector: "disk_health",
    Body: DiskHealthW,
  },
  {
    type: "storage-forecast",
    label: "Storage forecast",
    description: "Days until the main volume is full",
    icon: TrendingUp,
    span: 3,
    rows: 1,
    optin: "metrics",
    Body: ForecastW,
  },
  {
    type: "throughput",
    label: "Network throughput",
    description: "Download and upload rates",
    icon: ArrowUpDown,
    span: 6,
    rows: 2,
    optin: "metrics",
    Body: ThroughputW,
  },
  {
    type: "ports",
    label: "Listening ports",
    description: "Open ports on this device",
    icon: Plug,
    span: 3,
    rows: 1,
    optin: "ports",
    Body: PortsW,
  },
  {
    type: "battery",
    label: "Battery",
    description: "Charge and health",
    icon: BatteryMedium,
    span: 3,
    rows: 1,
    optin: "metrics",
    collector: "battery",
    Body: BatteryW,
  },
  {
    type: "failed-units",
    label: "Failed units",
    description: "Failed systemd units",
    icon: TriangleAlert,
    span: 3,
    rows: 2,
    optin: "services",
    collector: "services",
    Body: FailedUnits,
  },
  {
    type: "timers",
    label: "Timers",
    description: "Next scheduled systemd timers",
    icon: CalendarClock,
    span: 3,
    rows: 2,
    optin: "services",
    collector: "services",
    Body: Timers,
  },
  {
    type: "security-events",
    label: "Security events",
    description: "Failed sign-ins in 24 hours",
    icon: ShieldAlert,
    span: 3,
    rows: 1,
    optin: "security",
    Body: SecurityW,
  },
  {
    type: "notes",
    label: "Notes",
    description: "Your notes about this device",
    icon: StickyNote,
    span: 3,
    rows: 2,
    Body: NotesW,
  },
  {
    type: "load-pressure",
    label: "Load and pressure",
    description: "Load average and CPU pressure",
    icon: Waves,
    span: 3,
    rows: 1,
    optin: "metrics",
    Body: LoadW,
  },
];
export const widgetDef = (type: string) => CATALOG.find((w) => w.type === type);

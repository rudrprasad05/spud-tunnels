import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import type { ColumnDef } from "@tanstack/react-table";
import { RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { DataTable } from "@/components/kana/data-table";
import { AlertEmailPanel, PhonesPanel, UpdatePolicyPanel } from "@/pages/fleet-settings-panels";
import { LineChart } from "@/components/kana/line-chart";
import { EmptyState, LoadingRows, Page, PageHeader, Panel, Segmented } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { useQuery } from "@tanstack/react-query";
import * as api from "@/lib/api";
import type { ManagedDevice, MetricRange } from "@/lib/api";
import { fromUnix, versionLabel } from "@/lib/format";
import { devicePath } from "@/lib/nav";
import { useDevices, useFleetIncidents } from "@/lib/queries";
import { stateTone } from "@/lib/status";

type Row = ReturnType<typeof useFleetIncidents>["firing"][number];

export function FleetAlertsPage() {
  const { firing, history, loading, devices } = useFleetIncidents();
  const unreachable = (devices.data ?? []).filter((d) => d.reachability !== "online");
  const cols = useMemo(
    () =>
      [
        {
          id: "device",
          accessorFn: (a) => a.deviceName,
          header: "Device",
          cell: ({ row }) => (
            <Link className="font-semibold hover:underline" to={devicePath(row.original.deviceId)}>
              {row.original.deviceName}
            </Link>
          ),
        },
        {
          id: "msg",
          accessorFn: (a) => a.message,
          header: "Alert",
          cell: ({ row }) => (
            <span>
              {row.original.message}
              <span className="block text-xs text-muted-foreground">{row.original.rule}</span>
            </span>
          ),
        },
        {
          id: "sev",
          accessorFn: (a) => a.severity,
          header: "Severity",
          cell: ({ row }) => (
            <ToneBadge
              tone={
                row.original.severity === "critical"
                  ? "destructive"
                  : row.original.severity === "warning"
                    ? "warning"
                    : "muted"
              }
            >
              {row.original.severity}
            </ToneBadge>
          ),
        },
        {
          id: "since",
          accessorFn: (a) => a.since,
          header: "Since",
          cell: ({ row }) => <RelTime value={fromUnix(row.original.since)} />,
        },
        {
          id: "end",
          accessorFn: (a) => a.resolvedAt ?? 0,
          header: "Resolved",
          cell: ({ row }) =>
            row.original.resolvedAt ? (
              <RelTime value={fromUnix(row.original.resolvedAt)} />
            ) : (
              <span className="text-muted-foreground">firing</span>
            ),
        },
      ] as ColumnDef<Row, unknown>[],
    [],
  );
  const card = (a: Row) => (
    <div className="flex flex-col gap-1">
      <div className="flex items-center justify-between gap-2">
        <span className="font-semibold">{a.deviceName}</span>
        <ToneBadge tone={a.severity === "critical" ? "destructive" : "warning"}>{a.severity}</ToneBadge>
      </div>
      <span className="text-xs text-muted-foreground">{a.message}</span>
    </div>
  );
  return (
    <Page wide>
      <PageHeader
        eyebrow="Fleet"
        title="Alerts"
        description="Each device evaluates its own rules; this page gathers what every reachable device reports. Email delivery isn't set up yet."
      />
      {unreachable.length ? (
        <p className="text-[13px] text-warning">
          Not included: {unreachable.map((d) => d.name).join(", ")} (not reachable from this hub).
        </p>
      ) : null}
      <Tabs defaultValue="active">
        <TabsList>
          <TabsTrigger value="active">Active ({firing.length})</TabsTrigger>
          <TabsTrigger value="history">History</TabsTrigger>
        </TabsList>
        <TabsContent value="active">
          <Panel>
            {loading ? (
              <LoadingRows />
            ) : (
              <DataTable
                label="Active alerts"
                columns={cols.slice(0, 4)}
                data={firing}
                getRowId={(a) => `${a.deviceId}-${a.id}`}
                searchText={(a) => `${a.deviceName} ${a.message}`}
                renderCard={card}
                empty={{
                  title: "No active alerts",
                  description: "Every reachable device is within its rules.",
                }}
              />
            )}
          </Panel>
        </TabsContent>
        <TabsContent value="history">
          <Panel>
            {loading ? (
              <LoadingRows />
            ) : (
              <DataTable
                label="Alert history"
                columns={cols}
                data={history}
                getRowId={(a) => `${a.deviceId}-${a.id}`}
                searchText={(a) => `${a.deviceName} ${a.message}`}
                renderCard={card}
                empty={{ title: "No past alerts" }}
              />
            )}
          </Panel>
        </TabsContent>
      </Tabs>
    </Page>
  );
}

export function FleetUpdatesPage() {
  const q = useDevices();
  const hub = q.data?.find((d) => d.isHub);
  const sp = useQuery({
    queryKey: ["updates", hub?.id ?? ""],
    queryFn: () => api.getUpdates(hub!.id),
    enabled: !!hub,
    retry: 0,
  });
  const rows = q.data ?? [];
  const latest = sp.data?.latestVersion;
  const cols = useMemo(
    () =>
      [
        {
          id: "name",
          accessorFn: (d) => d.name,
          header: "Device",
          cell: ({ row }) => (
            <Link className="font-semibold hover:underline" to={devicePath(row.original.id, "updates")}>
              {row.original.name}
            </Link>
          ),
        },
        {
          id: "ver",
          accessorFn: (d) => d.agentVersion,
          header: "Spudshell",
          cell: ({ row }) => <span className="figures">{versionLabel(row.original.agentVersion)}</span>,
        },
        {
          id: "state",
          accessorFn: (d) => d.agentVersion,
          header: "State",
          cell: ({ row }) =>
            latest ? (
              <ToneBadge
                tone={stateTone(
                  row.original.agentVersion === latest.replace(/^v/, "") ||
                    row.original.agentVersion === latest
                    ? "up-to-date"
                    : "pending",
                )}
              >
                {row.original.agentVersion === latest.replace(/^v/, "") ||
                row.original.agentVersion === latest
                  ? "Up to date"
                  : "Behind"}
              </ToneBadge>
            ) : (
              <span className="text-muted-foreground">unknown</span>
            ),
        },
        {
          id: "os",
          accessorFn: (d) => d.counts.pendingUpdates ?? -1,
          header: "OS updates",
          cell: ({ row }) => (
            <span className="figures">{row.original.counts.pendingUpdates ?? "not reported"}</span>
          ),
        },
        {
          id: "rb",
          accessorFn: (d) => String(d.counts.rebootRequired),
          header: "Reboot",
          cell: ({ row }) =>
            row.original.counts.rebootRequired == null ? (
              <span className="text-muted-foreground">—</span>
            ) : row.original.counts.rebootRequired ? (
              <ToneBadge tone="warning">required</ToneBadge>
            ) : (
              <span>no</span>
            ),
        },
      ] as ColumnDef<ManagedDevice, unknown>[],
    [latest],
  );
  return (
    <Page wide>
      <PageHeader
        eyebrow="Fleet"
        title="Updates"
        description={
          latest
            ? `Latest Spudshell release on the ${sp.data?.channel} channel: ${versionLabel(latest)}`
            : "Spudshell release status comes from GitHub; check it on a device's Updates page."
        }
        actions={
          hub ? (
            <Button
              variant="outline"
              onClick={async () => {
                try {
                  await api.checkForUpdates(hub.id);
                  toast.success("Checked");
                  void sp.refetch();
                } catch (e) {
                  toast.error((e as Error).message);
                }
              }}
            >
              <RefreshCw /> Check now
            </Button>
          ) : null
        }
      />
      <Panel description="Installing updates from the UI isn't available yet; update each device with its installer. Package counts need the OS update source turned on per device.">
        {q.isPending ? (
          <LoadingRows />
        ) : (
          <DataTable
            label="Fleet updates"
            columns={cols}
            data={rows}
            getRowId={(d) => d.id}
            searchText={(d) => d.name}
            renderCard={(d) => (
              <div className="flex justify-between">
                <span className="font-semibold">{d.name}</span>
                <span className="figures">{versionLabel(d.agentVersion)}</span>
              </div>
            )}
          />
        )}
      </Panel>
    </Page>
  );
}

function PasswordForm() {
  const [cur, setCur] = useState("");
  const [next, setNext] = useState("");
  const [codes, setCodes] = useState<string[] | null>(null);
  return (
    <Panel
      title="Password"
      description="Changing it signs out every session on every device and issues new recovery codes."
    >
      <form
        className="flex max-w-md flex-col gap-3"
        onSubmit={async (e) => {
          e.preventDefault();
          try {
            const r = await api.changePassword(cur, next);
            setCodes(r.recoveryCodes ?? []);
            setCur("");
            setNext("");
            toast.success("Password changed");
          } catch (x) {
            toast.error((x as Error).message);
          }
        }}
      >
        <div className="grid gap-1.5">
          <Label htmlFor="cp">Current password</Label>
          <Input
            id="cp"
            type="password"
            autoComplete="current-password"
            value={cur}
            onChange={(e) => setCur(e.target.value)}
            required
          />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="np">New password (12+ characters)</Label>
          <Input
            id="np"
            type="password"
            autoComplete="new-password"
            minLength={12}
            value={next}
            onChange={(e) => setNext(e.target.value)}
            required
          />
        </div>
        <Button type="submit" className="w-fit" disabled={next.length < 12 || !cur}>
          Change password
        </Button>
      </form>
      {codes ? (
        <div className="mt-4">
          <p className="text-[13px] font-bold">New recovery codes — shown once:</p>
          <ul className="figures mt-2 grid grid-cols-2 gap-2 rounded-md bg-muted p-3 text-[13px]">
            {codes.map((c) => (
              <li key={c}>{c}</li>
            ))}
          </ul>
        </div>
      ) : null}
    </Panel>
  );
}

export function FleetSettingsPage() {
  const [params, setParams] = useSearchParams();
  const tab = params.get("tab") ?? "security";
  return (
    <Page>
      <PageHeader eyebrow="Fleet" title="Settings" />
      <Tabs value={tab} onValueChange={(v) => setParams({ tab: v }, { replace: true })}>
        <TabsList>
          <TabsTrigger value="security">Security</TabsTrigger>
          <TabsTrigger value="phones">Phones</TabsTrigger>
          <TabsTrigger value="alerts">Alert delivery</TabsTrigger>
          <TabsTrigger value="updates">Update policy</TabsTrigger>
        </TabsList>
        <TabsContent value="security">
          <PasswordForm />
        </TabsContent>
        <TabsContent value="phones">
          <PhonesPanel />
        </TabsContent>
        <TabsContent value="alerts">
          <AlertEmailPanel />
        </TabsContent>
        <TabsContent value="updates">
          <UpdatePolicyPanel />
        </TabsContent>
      </Tabs>
    </Page>
  );
}

const COMPARE_METRICS = [
  { v: "cpu.usage", l: "CPU usage", unit: "%" },
  { v: "mem.usage", l: "Memory usage", unit: "%" },
  { v: "disk.usage", l: "Storage usage", unit: "%" },
  { v: "temp", l: "Temperature", unit: " °C" },
];
const RANGES: MetricRange[] = ["1h", "6h", "24h", "7d"];
const GRID_POINTS = 240;

function evenGrid(t0: number, t1: number, n: number): number[] {
  if (t1 <= t0) return [t0];
  return Array.from({ length: n }, (_, i) => t0 + ((t1 - t0) * i) / (n - 1));
}

/**
 * Put one device's samples on the shared, evenly spaced time axis. A grid point
 * with samples nearby takes their mean; one between two of the device's samples
 * is drawn as a straight line between them. A silence longer than 2.5x its usual interval (device off or
 * unreachable) stays a gap, and nothing is invented before its first or after
 * its last sample.
 */
function alignSeries(points: readonly (readonly number[])[], times: number[]): (number | null)[] {
  const pts = points
    .map((p) => [p[0], p[1]] as const)
    .filter((p) => Number.isFinite(p[1]))
    .sort((a, b) => a[0] - b[0]);
  if (!pts.length) return times.map(() => null);
  const steps = pts
    .slice(1)
    .map((p, i) => p[0] - pts[i][0])
    .sort((a, b) => a - b);
  const maxGap = (steps[Math.floor(steps.length / 2)] || 60) * 2.5;
  // Each grid point shows the mean of the samples nearest to it, so a dense
  // series is smoothed rather than sampled at arbitrary instants.
  const half = times.length > 1 ? (times[1] - times[0]) / 2 : 0;
  let b = 0;
  const means = times.map((t) => {
    while (b < pts.length && pts[b][0] < t - half) b++;
    let sum = 0;
    let n = 0;
    for (let k = b; k < pts.length && pts[k][0] < t + half; k++) {
      sum += pts[k][1];
      n++;
    }
    return n ? sum / n : null;
  });
  let j = 0;
  return times.map((t, i) => {
    if (means[i] != null) return means[i];
    while (j < pts.length - 1 && pts[j + 1][0] <= t) j++;
    const [ta, va] = pts[j];
    if (t === ta) return va;
    if (t < ta || j === pts.length - 1) return null;
    const [tb, vb] = pts[j + 1];
    if (tb - ta > maxGap) return null;
    return va + ((vb - va) * (t - ta)) / (tb - ta);
  });
}

export function FleetComparePage() {
  const devices = useDevices();
  const [sel, setSel] = useState<string[]>([]);
  const [metric, setMetric] = useState("cpu.usage");
  const [range, setRange] = useState<MetricRange>("6h");
  const chosen = sel.length >= 2 ? sel : (devices.data ?? []).slice(0, 4).map((d) => d.id);
  const q = useQuery({
    queryKey: ["compare", chosen.join(","), metric, range],
    queryFn: () => api.getCompare(chosen, metric, range),
    enabled: chosen.length >= 2,
    retry: 0,
    refetchInterval: 30_000,
  });
  const m = COMPARE_METRICS.find((x) => x.v === metric)!;
  // One evenly spaced time axis for every device. Merging each device's own
  // sample times instead gives a jagged axis on which every line breaks apart.
  const stamps = (q.data?.series ?? []).flatMap((s) => s.points.map((p) => p[0]));
  const times = stamps.length ? evenGrid(Math.min(...stamps), Math.max(...stamps), GRID_POINTS) : [];
  return (
    <Page wide>
      <PageHeader
        eyebrow="Fleet"
        title="Compare"
        description="Two to four devices on one metric. A device that is off or unreachable is shown as such, not as zero."
      />
      <div className="flex flex-wrap items-center gap-3">
        <Select value={metric} onValueChange={setMetric}>
          <SelectTrigger aria-label="Metric" className="w-48">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {COMPARE_METRICS.map((x) => (
              <SelectItem key={x.v} value={x.v}>
                {x.l}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Segmented label="Time range" value={range} options={RANGES} onChange={setRange} />
      </div>
      <div className="flex flex-wrap gap-2" role="group" aria-label="Devices to compare">
        {(devices.data ?? []).map((d) => {
          const on = chosen.includes(d.id);
          return (
            <Button
              key={d.id}
              variant={on ? "default" : "outline"}
              size="sm"
              aria-pressed={on}
              onClick={() =>
                setSel(on ? chosen.filter((x) => x !== d.id) : chosen.length < 4 ? [...chosen, d.id] : chosen)
              }
            >
              {d.name}
            </Button>
          );
        })}
      </div>
      <Panel title={m.l}>
        {chosen.length < 2 ? (
          <EmptyState title="Pair another device to compare" description="You need at least two devices." />
        ) : q.isPending ? (
          <LoadingRows rows={3} />
        ) : q.isError ? (
          <EmptyState title="Couldn't compare" description={q.error.message} />
        ) : (
          <>
            {times.length ? (
              <LineChart
                label={m.l}
                times={times.map((t) => t * 1000)}
                unit={m.unit}
                height={280}
                domain={m.unit === "%" ? [0, 100] : undefined}
                gapMs={Infinity}
                fill={false}
                endLabels
                series={q.data.series
                  .filter((s) => s.state === "ok")
                  .map((s) => ({ label: s.name, values: alignSeries(s.points, times) }))}
              />
            ) : (
              <EmptyState title="No samples in this range" />
            )}
            <ul className="mt-3 flex flex-col gap-1 text-[13px]">
              {q.data.series
                .filter((s) => s.state !== "ok")
                .map((s) => (
                  <li key={s.deviceId}>
                    <span className="font-semibold">{s.name}:</span> {s.state}
                    {s.reason ? ` · ${s.reason}` : ""}
                  </li>
                ))}
            </ul>
          </>
        )}
      </Panel>
    </Page>
  );
}

import { useSearchParams } from "react-router";
import { DevicePage } from "@/components/kana/device-page";
import { LineChart } from "@/components/kana/line-chart";
import { EmptyState, ErrorBanner, LoadingRows, Panel, Segmented, StatCard } from "@/components/kana/page";
import { useCurrentDevice } from "@/hooks/use-device";
import { METRIC_RANGES, type MetricRange } from "@/lib/api";
import { formatBytes, formatPercent, formatUptime, osFamily } from "@/lib/format";
import { hasData, primaryStorage, primaryTemperature, seriesOf } from "@/lib/metrics";
import { useDeviceMetrics, useMetricHistory } from "@/lib/queries";

export function DeviceMetricsPage() {
  const { id, device } = useCurrentDevice();
  const [params, setParams] = useSearchParams();
  const range = (METRIC_RANGES as string[]).includes(params.get("range") ?? "")
    ? (params.get("range") as MetricRange)
    : "24h";
  const live = useDeviceMetrics(id);
  const h = useMetricHistory(id, range);
  const t = live.data ?? device?.metrics;
  const fam = osFamily(device?.os);
  const os = fam ? fam[0].toUpperCase() + fam.slice(1) : "this device";
  const store = primaryStorage(t);
  const temp = primaryTemperature(t);

  const charts: {
    key: string;
    title: string;
    unit: string;
    pick: Parameters<typeof seriesOf>[1];
    domain?: [number, number];
    threshold?: number;
    unsupported?: boolean;
    format?: (v: number) => string;
  }[] = [
    {
      key: "cpu",
      title: "CPU usage",
      unit: "%",
      pick: (p) => p.cpuUsagePercent,
      domain: [0, 100],
      threshold: 85,
    },
    {
      key: "mem",
      title: "Memory usage",
      unit: "%",
      pick: (p) => p.memoryUsagePercent,
      domain: [0, 100],
      threshold: 90,
    },
    {
      key: "disk",
      title: "Storage usage",
      unit: "%",
      pick: (p) => p.storageUsagePercent,
      domain: [0, 100],
      threshold: 90,
    },
    {
      key: "temp",
      title: "CPU temperature",
      unit: " °C",
      pick: (p) => p.cpuTemperatureCelsius,
      unsupported: !t?.temperatures?.length,
    },
    { key: "fan", title: "Fan speed", unit: " rpm", pick: (p) => p.fanRpm, unsupported: !t?.fans?.length },
  ];

  return (
    <DevicePage
      wide
      actions={
        <Segmented
          label="Time range"
          value={range}
          options={METRIC_RANGES}
          onChange={(r) =>
            setParams(
              (p) => {
                const n = new URLSearchParams(p);
                n.set("range", r);
                return n;
              },
              { replace: true },
            )
          }
        />
      }
    >
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-5">
        <StatCard
          label="CPU"
          value={<span className="figures">{formatPercent(t?.cpu.usagePercent)}</span>}
          hint={t ? `${t.cpu.logicalCores} cores` : "No telemetry"}
        />
        <StatCard
          label="Memory"
          value={<span className="figures">{formatPercent(t?.memory.usagePercent)}</span>}
          hint={
            t ? `${formatBytes(t.memory.usedBytes)} / ${formatBytes(t.memory.totalBytes)}` : "No telemetry"
          }
        />
        <StatCard
          label="Storage"
          value={<span className="figures">{formatPercent(store?.usagePercent)}</span>}
          hint={store ? `${store.mountPoint} · ${formatBytes(store.availableBytes)} free` : "No telemetry"}
        />
        <StatCard
          label="Temperature"
          value={
            temp ? (
              <span className="figures">{temp.valueCelsius.toFixed(0)} °C</span>
            ) : (
              <span className="text-base text-muted-foreground">Unsupported</span>
            )
          }
          hint={temp ? temp.name : `No sensor on ${os}`}
        />
        <StatCard
          label="Uptime"
          value={<span className="figures">{formatUptime(t?.uptimeSeconds ?? device?.uptimeSeconds)}</span>}
        />
      </div>
      {h.isError && !h.data ? (
        <ErrorBanner title="History unavailable" message={h.error.message} onRetry={() => void h.refetch()} />
      ) : null}
      <div className="grid gap-6 lg:grid-cols-2">
        {charts.map((c) => {
          const s = seriesOf(h.data, c.pick);
          const body =
            c.unsupported && !hasData(s) ? (
              <EmptyState
                title={`Unsupported on ${os}`}
                description="This device reports no sensor for this metric. Nothing is plotted."
                className="py-8"
              />
            ) : h.isPending ? (
              <LoadingRows rows={3} />
            ) : !hasData(s) ? (
              <EmptyState
                title="No samples in this range"
                description="Gaps are shown as gaps, never as zero."
                className="py-8"
              />
            ) : (
              <LineChart
                label={c.title}
                times={s.times}
                series={[{ label: c.title, values: s.values }]}
                unit={c.unit}
                domain={c.domain}
                height={200}
                thresholds={
                  c.threshold ? [{ value: c.threshold, label: `alert ${c.threshold}%`, tone: "warning" }] : []
                }
              />
            );
          return (
            <Panel
              key={c.key}
              title={c.title}
              description={range === "1h" ? "Last hour" : `Last ${range}`}
              updatedAt={h.dataUpdatedAt}
              stale={h.isError}
            >
              {body}
            </Panel>
          );
        })}
      </div>
    </DevicePage>
  );
}

import type { DeviceTelemetry, MetricHistory, MetricPoint, StorageVolume } from "@/lib/api";

export const primaryStorage = (t?: DeviceTelemetry): StorageVolume | undefined =>
  t?.storage.find((v) => v.mountPoint === "/") ?? t?.storage[0];
export const primaryTemperature = (t?: DeviceTelemetry) =>
  t?.temperatures?.find((s) => /cpu|package|core/i.test(s.name)) ?? t?.temperatures?.[0];

export type Series = { times: number[]; values: (number | null)[] };
/** Missing values stay `null`: charts break the line there and never plot zero. */
export function seriesOf(h: MetricHistory | undefined, pick: (p: MetricPoint) => number | null): Series {
  const pts = h?.points ?? [];
  return { times: pts.map((p) => new Date(p.timestamp).getTime()), values: pts.map(pick) };
}
export const hasData = (s: Series) => s.values.some((v) => v != null);
export const lastValue = (s: Series) => {
  for (let i = s.values.length - 1; i >= 0; i--) if (s.values[i] != null) return s.values[i];
  return null;
};
export function peakIndex(values: (number | null)[]) {
  let b = -1;
  values.forEach((v, i) => {
    if (v != null && (b < 0 || v > (values[b] as number))) b = i;
  });
  return b;
}

/** Sum the per-subject series with the given name into one aligned series (e.g. all interfaces). */
export function sumSeries(
  series: { name: string; points: [number, number, number, number][] }[],
  name: string,
): Series {
  const acc = new Map<number, number>();
  for (const s of series)
    if (s.name === name) for (const [t, v] of s.points) acc.set(t, (acc.get(t) ?? 0) + v);
  const times = [...acc.keys()].sort((a, b) => a - b);
  return { times: times.map((t) => t * 1000), values: times.map((t) => acc.get(t) ?? null) };
}

import { useEffect, useId, useMemo, useRef, useState } from "react";
import { cn } from "@/lib/utils";

export type ChartSeries = {
  label: string;
  values: (number | null)[];
  color?: "primary" | "warning" | "success" | "muted";
};
export type Threshold = { value: number; label: string; tone: "warning" | "destructive" };

const COLORS = {
  primary: "var(--color-primary)",
  warning: "var(--color-warning)",
  success: "var(--color-success)",
  muted: "var(--color-muted-foreground)",
} as const;
const ORDER = ["primary", "warning", "success", "muted"] as const;

type Props = {
  /** Epoch ms for each sample. */
  times: number[];
  series: ChartSeries[]; // four or fewer
  height?: number;
  unit?: string;
  format?: (v: number) => string;
  domain?: [number, number];
  thresholds?: Threshold[];
  /** A gap larger than this many ms between samples is drawn as a break. */
  gapMs?: number;
  label: string;
  className?: string;
  /** Write each series' name at the right edge, level with its last value. */
  endLabels?: boolean;
  /** Shade the area under the first series. Off when series are peers. */
  fill?: boolean;
};

const M = { top: 8, right: 8, bottom: 22, left: 40 };

export function LineChart({
  times,
  series,
  height = 180,
  unit = "",
  format,
  domain,
  thresholds = [],
  gapMs,
  label,
  className,
  endLabels = false,
  fill = true,
}: Props) {
  const ref = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(600);
  const [hover, setHover] = useState<number | null>(null);
  const gradId = useId();

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setWidth(Math.max(200, e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const fmt = format ?? ((v: number) => `${Number.isInteger(v) ? v : v.toFixed(1)}${unit}`);
  const sers = series.slice(0, 4);

  const geo = useMemo(() => {
    const t0 = times[0] ?? 0;
    const t1 = times[times.length - 1] ?? t0 + 1;
    const all: number[] = sers
      .flatMap((s) => s.values)
      .filter((v): v is number => v != null && Number.isFinite(v));
    const lo = domain ? domain[0] : Math.min(0, ...all);
    let hi = domain ? domain[1] : Math.max(1, ...all);
    if (!domain) hi = hi * 1.1;
    if (hi === lo) hi = lo + 1;
    // Median step decides what counts as a gap.
    const steps = times
      .slice(1)
      .map((t, i) => t - times[i])
      .sort((a, b) => a - b);
    const step = steps[Math.floor(steps.length / 2)] || 60_000;
    return { t0, t1: t1 === t0 ? t0 + 1 : t1, lo, hi, gap: gapMs ?? step * 2.5 };
  }, [times, sers, domain, gapMs]);

  const right = endLabels
    ? Math.max(M.right, 14 + 6.5 * Math.max(0, ...sers.map((s) => s.label.length)))
    : M.right;
  const iw = width - M.left - right;
  const ih = height - M.top - M.bottom;
  const x = (t: number) => M.left + ((t - geo.t0) / (geo.t1 - geo.t0)) * iw;
  const y = (v: number) => M.top + ih - ((v - geo.lo) / (geo.hi - geo.lo)) * ih;

  /** Path segments split at nulls and time gaps; nothing is ever plotted as zero. */
  const segments = (values: (number | null)[]) => {
    const out: { t: number; v: number }[][] = [];
    let cur: { t: number; v: number }[] = [];
    values.forEach((v, i) => {
      const t = times[i];
      const broke = cur.length > 0 && t - cur[cur.length - 1].t > geo.gap;
      if (v == null || !Number.isFinite(v)) {
        if (cur.length) out.push(cur);
        cur = [];
        return;
      }
      if (broke) {
        out.push(cur);
        cur = [];
      }
      cur.push({ t, v });
    });
    if (cur.length) out.push(cur);
    return out;
  };

  const ticksY = [0, 0.25, 0.5, 0.75, 1].map((f) => geo.lo + (geo.hi - geo.lo) * f);
  const span = geo.t1 - geo.t0;
  const timeFmt = (t: number) => {
    const d = new Date(t);
    return span > 36 * 3600_000
      ? d.toLocaleDateString(undefined, { month: "short", day: "numeric" })
      : d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hour12: false });
  };
  const nTicks = Math.max(2, Math.min(6, Math.floor(iw / 90)));
  const ticksX = Array.from({ length: nTicks }, (_, i) => geo.t0 + (span * i) / (nTicks - 1));

  const onMove = (e: React.PointerEvent<SVGSVGElement>) => {
    const rect = e.currentTarget.getBoundingClientRect();
    const px = e.clientX - rect.left;
    if (times.length === 0) return;
    const t = geo.t0 + ((px - M.left) / iw) * (geo.t1 - geo.t0);
    let best = 0;
    for (let i = 1; i < times.length; i++) if (Math.abs(times[i] - t) < Math.abs(times[best] - t)) best = i;
    setHover(best);
  };

  const hx = hover != null ? x(times[hover]) : null;
  const tip = hover != null ? sers.map((s, i) => ({ s, i, v: s.values[hover] })) : [];
  const flip = hx != null && hx > width * 0.6;

  return (
    <div ref={ref} className={cn("relative w-full", className)}>
      <svg
        role="img"
        aria-label={label}
        width={width}
        height={height}
        className="touch-pan-y select-none"
        onPointerMove={onMove}
        onPointerDown={onMove}
        onPointerLeave={(e) => {
          if (e.pointerType === "mouse") setHover(null);
        }}
      >
        <defs>
          <linearGradient id={gradId} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--color-accent)" stopOpacity="0.7" />
            <stop offset="1" stopColor="var(--color-accent)" stopOpacity="0.7" />
          </linearGradient>
        </defs>
        {ticksY.map((v) => (
          <g key={v}>
            <line
              x1={M.left}
              x2={width - right}
              y1={y(v)}
              y2={y(v)}
              stroke="var(--color-border)"
              strokeWidth={1}
            />
            <text
              x={M.left - 6}
              y={y(v) + 3}
              textAnchor="end"
              className="figures"
              fontSize={10}
              fill="var(--color-muted-foreground)"
            >
              {fmt(v)}
            </text>
          </g>
        ))}
        {ticksX.map((t, i) => (
          <text
            key={i}
            x={x(t)}
            y={height - 6}
            textAnchor={i === 0 ? "start" : i === ticksX.length - 1 ? "end" : "middle"}
            className="figures"
            fontSize={10}
            fill="var(--color-muted-foreground)"
          >
            {timeFmt(t)}
          </text>
        ))}
        {thresholds.map((th) => (
          <g key={th.label}>
            <line
              x1={M.left}
              x2={width - right}
              y1={y(th.value)}
              y2={y(th.value)}
              stroke={th.tone === "warning" ? COLORS.warning : "var(--color-destructive)"}
              strokeWidth={1}
              strokeDasharray="4 3"
            />
            <text
              x={width - right - 2}
              y={y(th.value) - 3}
              textAnchor="end"
              fontSize={10}
              fill={th.tone === "warning" ? COLORS.warning : "var(--color-destructive)"}
            >
              {th.label}
            </text>
          </g>
        ))}
        {sers.map((s, si) => {
          const color = COLORS[s.color ?? ORDER[si]];
          return segments(s.values).map((seg, k) => {
            const d = seg.map((p, i) => `${i ? "L" : "M"}${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join("");
            return (
              <g key={`${si}-${k}`}>
                {fill && si === 0 && seg.length > 1 ? (
                  <path
                    d={`${d}L${x(seg[seg.length - 1].t).toFixed(1)},${y(geo.lo)}L${x(seg[0].t).toFixed(1)},${y(geo.lo)}Z`}
                    fill={`url(#${gradId})`}
                  />
                ) : null}
                <path
                  d={d}
                  fill="none"
                  stroke={color}
                  strokeWidth={2}
                  strokeLinejoin="round"
                  strokeLinecap="round"
                />
                {seg.length === 1 ? <circle cx={x(seg[0].t)} cy={y(seg[0].v)} r={2.5} fill={color} /> : null}
              </g>
            );
          });
        })}
        {endLabels
          ? (() => {
              const ends = sers
                .map((s, i) => {
                  let k = s.values.length - 1;
                  while (k >= 0 && (s.values[k] == null || !Number.isFinite(s.values[k]!))) k--;
                  return k < 0 ? null : { s, i, y: y(s.values[k]!) };
                })
                .filter((e): e is { s: ChartSeries; i: number; y: number } => e != null)
                .sort((a, b) => a.y - b.y);
              // Push labels apart so they never overlap; keep them inside the plot.
              for (let k = 1; k < ends.length; k++) ends[k].y = Math.max(ends[k].y, ends[k - 1].y + 12);
              const over = ends.length ? ends[ends.length - 1].y - (M.top + ih) : 0;
              if (over > 0) ends.forEach((e) => (e.y -= over));
              return ends.map(({ s, i, y: ly }) => (
                <text
                  key={`end-${s.label}`}
                  x={M.left + iw + 6}
                  y={ly + 3.5}
                  fontSize={11}
                  fontWeight={600}
                  fill={COLORS[s.color ?? ORDER[i]]}
                >
                  {s.label}
                </text>
              ));
            })()
          : null}
        {hx != null ? (
          <g pointerEvents="none">
            <line
              x1={hx}
              x2={hx}
              y1={M.top}
              y2={M.top + ih}
              stroke="var(--color-muted-foreground)"
              strokeWidth={1}
            />
            {tip.map(({ s, i, v }) =>
              v != null ? (
                <circle
                  key={s.label}
                  cx={hx}
                  cy={y(v)}
                  r={3.5}
                  fill="var(--color-card)"
                  stroke={COLORS[s.color ?? ORDER[i]]}
                  strokeWidth={2}
                />
              ) : null,
            )}
          </g>
        ) : null}
      </svg>
      {hover != null && hx != null ? (
        <div
          className="figures pointer-events-none absolute top-1 z-10 rounded-md border bg-popover px-2 py-1 text-[11px] shadow"
          style={flip ? { right: width - hx + 8 } : { left: hx + 8 }}
        >
          <div className="text-muted-foreground">
            {new Date(times[hover]).toLocaleString(undefined, {
              month: "short",
              day: "numeric",
              hour: "2-digit",
              minute: "2-digit",
              second: span < 3 * 3600_000 ? "2-digit" : undefined,
              hour12: false,
            })}
          </div>
          {tip.map(({ s, i, v }) => (
            <div key={s.label} className="flex items-center gap-1.5">
              <span
                className="inline-block size-2 rounded-full"
                style={{ background: COLORS[s.color ?? ORDER[i]] }}
              />
              {s.label}: {v == null ? "no data" : fmt(v)}
            </div>
          ))}
        </div>
      ) : null}
      {sers.length > 1 ? (
        <ul className="mt-1 flex flex-wrap gap-x-4 gap-y-1 pl-10 text-[11px] text-muted-foreground">
          {sers.map((s, i) => (
            <li key={s.label} className="flex items-center gap-1.5">
              <span className="inline-block h-0.5 w-3" style={{ background: COLORS[s.color ?? ORDER[i]] }} />
              {s.label}
            </li>
          ))}
        </ul>
      ) : null}
    </div>
  );
}

/** Bars: `accent` bars, peak in `primary` (ui-design.md §7). */
export function BarChart({
  values,
  labels,
  height = 120,
  label,
}: {
  values: number[];
  labels?: string[];
  height?: number;
  label: string;
}) {
  const max = Math.max(1, ...values);
  const peak = values.indexOf(Math.max(...values));
  return (
    <div role="img" aria-label={label} className="flex items-end gap-1" style={{ height }}>
      {values.map((v, i) => (
        <div
          key={i}
          className="flex h-full flex-1 flex-col justify-end gap-1"
          title={labels?.[i] ? `${labels[i]}: ${v}` : String(v)}
        >
          <div
            className={cn("w-full rounded-sm", i === peak ? "bg-primary" : "bg-accent")}
            style={{ height: `${(v / max) * 100}%`, minHeight: 2 }}
          />
        </div>
      ))}
    </div>
  );
}

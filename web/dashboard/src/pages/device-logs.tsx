import { useMemo, useState } from "react";
import { useSearchParams } from "react-router";
import { Filter, RefreshCw, X } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { DevicePage } from "@/components/kana/device-page";
import { EmptyState, ErrorBanner, LoadingRows, Panel } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { useCurrentDevice } from "@/hooks/use-device";
import { useLogs } from "@/lib/queries";
import { severityTone } from "@/lib/status";

const SOURCES = [
  { v: "agent", l: "Agent" },
  { v: "system", l: "System" },
];
const LIMITS = ["100", "200", "500", "1000"];
const SEVERITIES = ["all", "error", "warning", "info"];
const WINDOWS: [string, string, number][] = [
  ["all", "All time", 0],
  ["15m", "Last 15 min", 15],
  ["1h", "Last hour", 60],
  ["6h", "Last 6 hours", 360],
  ["24h", "Last 24 hours", 1440],
];

type F = { source: string; search: string; limit: string; sev: string; win: string };

function FilterFields({ f, set, idp }: { f: F; set: (k: keyof F, v: string) => void; idp: string }) {
  return (
    <>
      <Select value={f.source} onValueChange={(v) => set("source", v)}>
        <SelectTrigger aria-label="Source" className="sm:w-32">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {SOURCES.map((s) => (
            <SelectItem key={s.v} value={s.v}>
              {s.l}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select value={f.win} onValueChange={(v) => set("win", v)}>
        <SelectTrigger aria-label="Time range" className="sm:w-36">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {WINDOWS.map(([v, l]) => (
            <SelectItem key={v} value={v}>
              {l}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select value={f.sev} onValueChange={(v) => set("sev", v)}>
        <SelectTrigger aria-label="Severity" className="sm:w-40">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {SEVERITIES.map((s) => (
            <SelectItem key={s} value={s}>
              {s === "all" ? "All severities" : s}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Select value={f.limit} onValueChange={(v) => set("limit", v)}>
        <SelectTrigger aria-label="Limit" className="sm:w-32">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {LIMITS.map((s) => (
            <SelectItem key={s} value={s}>
              {s} lines
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <Input
        id={`${idp}-q`}
        aria-label="Search logs"
        placeholder="Search…"
        value={f.search}
        onChange={(e) => set("search", e.target.value)}
        className="sm:max-w-xs sm:flex-1"
      />
    </>
  );
}

const sevOf = (l?: string, msg = "") => {
  const x = (l ?? "").toLowerCase();
  if (x) return x;
  return /\b(error|fail|fatal|panic)\b/i.test(msg) ? "error" : /\bwarn/i.test(msg) ? "warning" : "info";
};

export function DeviceLogsPage() {
  const { id } = useCurrentDevice();
  const [params, setParams] = useSearchParams();
  const [sheet, setSheet] = useState(false);
  const f: F = {
    source: params.get("source") ?? "agent",
    search: params.get("search") ?? "",
    limit: params.get("limit") ?? "200",
    sev: params.get("sev") ?? "all",
    win: params.get("win") ?? "all",
  };
  const set = (k: keyof F, v: string) =>
    setParams(
      (p) => {
        const n = new URLSearchParams(p);
        const def = { source: "agent", search: "", limit: "200", sev: "all", win: "all" }[k];
        if (v === def) n.delete(k);
        else n.set(k, v);
        return n;
      },
      { replace: true },
    );
  const q = useLogs(id, { source: f.source, limit: Number(f.limit) || 200, search: f.search });
  const active =
    (f.source !== "agent" ? 1 : 0) +
    (f.search ? 1 : 0) +
    (f.limit !== "200" ? 1 : 0) +
    (f.sev !== "all" ? 1 : 0) +
    (f.win !== "all" ? 1 : 0);
  const clear = () => setParams({}, { replace: true });

  const rows = useMemo(() => {
    const mins = WINDOWS.find((w) => w[0] === f.win)?.[2] ?? 0;
    const cutoff = mins ? Date.now() - mins * 60_000 : 0;
    return (q.data ?? []).filter((e) => {
      const t = new Date(e.timestamp).getTime();
      if (cutoff && !Number.isNaN(t) && t < cutoff) return false;
      if (f.sev !== "all") {
        const s = sevOf(e.level, e.message);
        const tone = severityTone(s);
        if (
          f.sev === "error"
            ? tone !== "destructive"
            : f.sev === "warning"
              ? tone !== "warning"
              : tone === "destructive" || tone === "warning"
        )
          return false;
      }
      return true;
    });
  }, [q.data, f.win, f.sev]);

  return (
    <DevicePage wide>
      <Panel
        title="Logs"
        updatedAt={q.dataUpdatedAt}
        stale={q.isError}
        actions={
          <Button variant="outline" size="sm" onClick={() => void q.refetch()} aria-label="Refresh logs">
            <RefreshCw className={q.isFetching ? "animate-spin" : ""} />{" "}
            <span className="hidden sm:inline">Refresh</span>
          </Button>
        }
      >
        <div
          className="mb-4 hidden flex-wrap items-center gap-2 sm:flex"
          role="search"
          aria-label="Log filters"
        >
          <FilterFields f={f} set={set} idp="d" />
          {active ? (
            <Button variant="ghost" size="sm" onClick={clear}>
              <X /> Clear all filters
            </Button>
          ) : null}
        </div>
        <div className="mb-4 flex gap-2 sm:hidden">
          <Input
            aria-label="Search logs"
            placeholder="Search…"
            value={f.search}
            onChange={(e) => set("search", e.target.value)}
          />
          <Button variant="outline" onClick={() => setSheet(true)}>
            <Filter /> Filters{active ? ` (${active})` : ""}
          </Button>
        </div>
        {q.isPending ? (
          <LoadingRows rows={6} />
        ) : q.isError && !q.data ? (
          <ErrorBanner title="Logs unavailable" message={q.error.message} onRetry={() => void q.refetch()} />
        ) : rows.length === 0 ? (
          <EmptyState
            title="No log lines match"
            description={active ? "Try clearing a filter." : "This source has no entries."}
            action={
              active ? (
                <Button variant="outline" size="sm" onClick={clear}>
                  Clear all filters
                </Button>
              ) : undefined
            }
          />
        ) : (
          <div className="overflow-x-auto rounded-md border bg-background">
            <ul className="figures min-w-[640px] divide-y text-xs leading-5" aria-label="Log lines">
              {rows.map((e, i) => {
                const sev = sevOf(e.level, e.message);
                return (
                  <li key={i} className="grid grid-cols-[150px_64px_84px_1fr] items-start gap-3 px-3 py-1.5">
                    <time dateTime={e.timestamp} className="text-muted-foreground">
                      {new Date(e.timestamp).toLocaleString(undefined, {
                        month: "short",
                        day: "2-digit",
                        hour: "2-digit",
                        minute: "2-digit",
                        second: "2-digit",
                        hour12: false,
                      })}
                    </time>
                    <span className="pt-px">
                      <ToneBadge tone={severityTone(sev)}>{sev}</ToneBadge>
                    </span>
                    <span className="truncate text-muted-foreground">{e.source}</span>
                    <span className="whitespace-pre-wrap break-words">{e.message}</span>
                  </li>
                );
              })}
            </ul>
          </div>
        )}
        <p className="figures mt-3 text-xs text-muted-foreground">
          Showing {rows.length} of {q.data?.length ?? 0} lines
        </p>
        <p className="mt-1 text-xs text-muted-foreground">
          Time range and severity are applied in the browser; the logs endpoint filters only by source, search
          and limit.
        </p>
      </Panel>

      <Sheet open={sheet} onOpenChange={setSheet}>
        <SheetContent>
          <SheetHeader>
            <SheetTitle>Filters</SheetTitle>
            <SheetDescription>Filters are kept in the page address.</SheetDescription>
          </SheetHeader>
          <div className="flex flex-col gap-3 px-5">
            <FilterFields f={f} set={set} idp="m" />
          </div>
          <SheetFooter>
            <Button variant="ghost" onClick={clear}>
              Clear all filters
            </Button>
            <Button onClick={() => setSheet(false)}>Done</Button>
          </SheetFooter>
        </SheetContent>
      </Sheet>
    </DevicePage>
  );
}

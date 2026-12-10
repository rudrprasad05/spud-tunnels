import { useEffect, useMemo, useState } from "react";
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
import { CollectionGate } from "@/components/kana/collection";
import { useCurrentDevice } from "@/hooks/use-device";
import { getLogs, type LogEntry, type LogQuery } from "@/lib/api";
import { useLogSources, useLogs } from "@/lib/queries";
import { severityTone } from "@/lib/status";

const SOURCES = [
  { v: "all", l: "All sources" },
  { v: "journal", l: "System journal" },
  { v: "file", l: "Log files" },
  { v: "docker", l: "Containers" },
  { v: "agent", l: "Agent" },
  { v: "security", l: "Security events" },
  { v: "audit", l: "Audit" },
];
const LIMITS = ["100", "200", "500", "1000"];
const SEVERITIES = [
  { v: "all", l: "All severities" },
  { v: "error,critical", l: "Errors" },
  { v: "warning", l: "Warnings" },
  { v: "info,debug", l: "Info and debug" },
];
const WINDOWS: [string, string][] = [
  ["1h", "Last hour"],
  ["6h", "Last 6 hours"],
  ["24h", "Last 24 hours"],
  ["7d", "Last 7 days"],
  ["30d", "Last 30 days"],
];
const DEFAULTS = { source: "all", search: "", limit: "200", sev: "all", win: "24h", unit: "", container: "" };
type F = typeof DEFAULTS;

function FilterFields({
  f,
  set,
  units,
  containers,
}: {
  f: F;
  set: (k: keyof F, v: string) => void;
  units: string[];
  containers: string[];
}) {
  const sel = (key: keyof F, label: string, opts: { v: string; l: string }[], cls: string) => (
    <Select
      value={f[key] || (key === "unit" || key === "container" ? "__any" : "")}
      onValueChange={(v) => set(key, v)}
    >
      <SelectTrigger aria-label={label} className={cls}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {opts.map((o) => (
          <SelectItem key={o.v} value={o.v}>
            {o.l}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
  return (
    <>
      {sel("source", "Source", SOURCES, "sm:w-40")}
      {sel(
        "win",
        "Time range",
        WINDOWS.map(([v, l]) => ({ v, l })),
        "sm:w-36",
      )}
      {sel("sev", "Severity", SEVERITIES, "sm:w-40")}
      {(f.source === "all" || f.source === "journal") && units.length
        ? sel(
            "unit",
            "Unit",
            [{ v: "__any", l: "Any unit" }, ...units.map((u) => ({ v: u, l: u }))],
            "sm:w-44",
          )
        : null}
      {(f.source === "all" || f.source === "docker") && containers.length
        ? sel(
            "container",
            "Container",
            [{ v: "__any", l: "Any container" }, ...containers.map((u) => ({ v: u, l: u }))],
            "sm:w-44",
          )
        : null}
      {sel(
        "limit",
        "Limit",
        LIMITS.map((l) => ({ v: l, l: `${l} lines` })),
        "sm:w-32",
      )}
      <Input
        aria-label="Search logs"
        placeholder="Search…"
        value={f.search}
        onChange={(e) => set("search", e.target.value)}
        className="sm:max-w-xs sm:flex-1"
      />
    </>
  );
}

export function DeviceLogsPage() {
  const { id, device } = useCurrentDevice();
  const [params, setParams] = useSearchParams();
  const [sheet, setSheet] = useState(false);
  const f: F = {
    source: params.get("source") ?? DEFAULTS.source,
    search: params.get("search") ?? "",
    limit: params.get("limit") ?? DEFAULTS.limit,
    sev: params.get("sev") ?? DEFAULTS.sev,
    win: params.get("win") ?? DEFAULTS.win,
    unit: params.get("unit") ?? "",
    container: params.get("container") ?? "",
  };
  const set = (k: keyof F, v: string) =>
    setParams(
      (p) => {
        const n = new URLSearchParams(p);
        if (v === DEFAULTS[k] || v === "__any") n.delete(k);
        else n.set(k, v);
        return n;
      },
      { replace: true },
    );
  const query: LogQuery = {
    source: f.source,
    level: f.sev === "all" ? "" : f.sev,
    search: f.search,
    unit: f.unit,
    container: f.container,
    range: f.win,
    limit: Number(f.limit) || 200,
  };
  const q = useLogs(id, query);
  const sources = useLogSources(id);
  const [older, setOlder] = useState<LogEntry[]>([]);
  const [cursor, setCursor] = useState<{ before?: number; more: boolean } | null>(null);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const key = JSON.stringify(query);
  useEffect(() => {
    setOlder([]);
    setCursor(null);
  }, [key]);
  const first = q.data;
  const nextBefore = cursor ? cursor.before : first?.nextBefore;
  const hasMore = cursor ? cursor.more : first?.hasMore;
  const loadOlder = async () => {
    if (!id || !nextBefore) return;
    setLoadingOlder(true);
    try {
      const r = await getLogs(id, { ...query, before: nextBefore });
      setOlder((o) => [...o, ...r.entries]);
      setCursor({ before: r.nextBefore, more: r.hasMore });
    } finally {
      setLoadingOlder(false);
    }
  };
  const rows = useMemo(() => [...(first?.entries ?? []), ...older], [first, older]);
  const active = Object.entries(DEFAULTS).filter(([k, d]) => f[k as keyof F] !== d).length;
  const clear = () => setParams({}, { replace: true });
  const failing = Object.entries(first?.sources ?? {}).filter(([, s]) => s.state !== "supported");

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
        <CollectionGate
          deviceId={id ?? ""}
          collection={
            q.data?.collection ?? (device && !device.optins.logs ? { state: "disabled" } : undefined)
          }
          title="Logs"
          optIn="Logs"
          hasData={rows.length > 0}
        >
          <div
            className="mb-4 hidden flex-wrap items-center gap-2 sm:flex"
            role="search"
            aria-label="Log filters"
          >
            <FilterFields
              f={f}
              set={set}
              units={sources.data?.units ?? []}
              containers={sources.data?.containers ?? []}
            />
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
          {failing.length ? (
            <ul className="mb-3 flex flex-col gap-1 text-xs text-muted-foreground">
              {failing.map(([name, s]) => (
                <li key={name}>
                  <span className="font-bold">{name}:</span> {s.state === "disabled" ? "off" : s.state}{" "}
                  {s.reason ? `· ${s.reason}` : ""}
                </li>
              ))}
            </ul>
          ) : null}
          {q.isPending ? (
            <LoadingRows rows={6} />
          ) : q.isError && !q.data ? (
            <ErrorBanner
              title="Logs unavailable"
              message={q.error.message}
              onRetry={() => void q.refetch()}
            />
          ) : rows.length === 0 ? (
            <EmptyState
              title="No log lines match"
              description={
                active ? "Try clearing a filter." : "The enabled sources have no entries in this range."
              }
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
                {rows.map((e, i) => (
                  <li
                    key={`${e.ts}-${i}`}
                    className="grid grid-cols-[150px_64px_110px_1fr] items-start gap-3 px-3 py-1.5"
                  >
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
                      <ToneBadge tone={severityTone(e.level)}>{e.level ?? "info"}</ToneBadge>
                    </span>
                    <span className="truncate text-muted-foreground" title={e.unit ?? e.source}>
                      {e.unit ?? e.source}
                    </span>
                    <span className="whitespace-pre-wrap break-words">{e.message}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          <div className="mt-3 flex items-center justify-between gap-3">
            <p className="figures text-xs text-muted-foreground">
              Showing {rows.length} lines, newest first. Filters run on the device.
            </p>
            {hasMore ? (
              <Button variant="outline" size="sm" disabled={loadingOlder} onClick={() => void loadOlder()}>
                {loadingOlder ? "Loading…" : "Load older"}
              </Button>
            ) : null}
          </div>
        </CollectionGate>
      </Panel>

      <Sheet open={sheet} onOpenChange={setSheet}>
        <SheetContent>
          <SheetHeader>
            <SheetTitle>Filters</SheetTitle>
            <SheetDescription>Filters are kept in the page address.</SheetDescription>
          </SheetHeader>
          <div className="flex flex-col gap-3 px-5">
            <FilterFields
              f={f}
              set={set}
              units={sources.data?.units ?? []}
              containers={sources.data?.containers ?? []}
            />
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

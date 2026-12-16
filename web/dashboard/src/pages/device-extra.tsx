import { useEffect, useState } from "react";
import { Link } from "react-router";
import { CircleStop } from "lucide-react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { DevicePage } from "@/components/kana/device-page";
import { CollectionGate, QueryBoundary } from "@/components/kana/collection";
import { LineChart } from "@/components/kana/line-chart";
import { StorageMapSection } from "@/components/kana/storage-map";
import { EmptyState, Panel, StatCard } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { useDirty } from "@/components/kana/dirty-guard";
import { useCurrentDevice } from "@/hooks/use-device";
import * as api from "@/lib/api";
import { formatBytes, formatPercent, formatRate, fromUnix } from "@/lib/format";
import { sumSeries } from "@/lib/metrics";
import { useNetwork, useNotes, useProcesses, useSecurity, useSeries, useStorage } from "@/lib/queries";

const PROTECTED = /^(spudshell|tailscale)/i;

function EndProcessDialog({
  proc,
  deviceId,
  deviceName,
  onClose,
}: {
  proc: api.Process | null;
  deviceId: string;
  deviceName: string;
  onClose: () => void;
}) {
  const [busy, setBusy] = useState<api.ProcessSignal | null>(null);
  const send = async (signal: api.ProcessSignal) => {
    if (!proc) return;
    setBusy(signal);
    try {
      const r = await api.endProcess(deviceId, proc, signal);
      const label = `${r.name} (pid ${r.pid})`;
      if (r.dryRun) toast.success(`${label}: helper is in dry-run mode, no signal was sent`);
      else if (r.exited) toast.success(`${label} ended`);
      else
        toast.warning(
          signal === "term"
            ? `${label} is still running after SIGTERM. Use Force kill if it does not stop.`
            : `${label} is still running after SIGKILL`,
        );
      onClose();
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(null);
    }
  };
  return (
    <AlertDialog open={!!proc} onOpenChange={(o) => !o && !busy && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            End {proc?.name} (pid {proc?.pid})?
          </AlertDialogTitle>
          <AlertDialogDescription>
            This signals the process on {deviceName}, owned by {proc?.user}. Unsaved work in it may be lost.
            The action is recorded in the audit log.
          </AlertDialogDescription>
        </AlertDialogHeader>
        {proc?.cmdline ? (
          <p className="figures break-all rounded-md bg-muted p-2 text-xs text-muted-foreground">
            {proc.cmdline}
          </p>
        ) : null}
        <p className="text-xs text-muted-foreground">
          End asks the process to stop (SIGTERM). Force kill stops it at once (SIGKILL) and gives it no chance
          to clean up.
        </p>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={!!busy}>Cancel</AlertDialogCancel>
          <Button variant="outline" disabled={!!busy} onClick={() => void send("kill")}>
            {busy === "kill" ? "Sending…" : "Force kill"}
          </Button>
          <Button variant="destructive" disabled={!!busy} onClick={() => void send("term")}>
            {busy === "term" ? "Sending…" : "End process"}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

export function DeviceProcessesPage() {
  const { id, device } = useCurrentDevice();
  const q = useProcesses(id);
  const qc = useQueryClient();
  const [ending, setEnding] = useState<api.Process | null>(null);
  return (
    <DevicePage>
      <QueryBoundary query={q}>
        {(r) => (
          <CollectionGate
            deviceId={id ?? ""}
            collection={r.collection}
            title="Processes"
            optIn="Processes"
            hasData={!!r.processes}
          >
            {r.processes ? (
              <div className="flex flex-col gap-4">
                {!r.endEnabled ? (
                  <p className="text-xs text-muted-foreground">
                    Ending processes is off for this device.{" "}
                    <Link className="underline" to={`/d/${encodeURIComponent(id ?? "")}/settings`}>
                      Turn it on in Settings
                    </Link>
                    .
                  </p>
                ) : null}
                <div className="grid gap-6 lg:grid-cols-2">
                  {(
                    [
                      ["Top by CPU", r.processes.topCpu],
                      ["Top by memory", r.processes.topMemory],
                    ] as const
                  ).map(([title, list]) => (
                    <Panel
                      key={title}
                      title={title}
                      description={`${r.processes!.total} processes${r.processes!.cpuKnown ? "" : " · CPU needs a second sample"}${r.processes!.commandLines ? "" : " · command lines are off"}`}
                    >
                      <ul className="flex flex-col divide-y">
                        {list.map((p) => (
                          <li
                            key={p.pid}
                            className="group grid grid-cols-[1fr_auto_auto] items-center gap-2 py-2 text-[13px]"
                          >
                            <span className="min-w-0">
                              <span className="font-semibold">{p.name}</span>{" "}
                              <span className="text-xs text-muted-foreground">
                                pid {p.pid} · {p.user}
                              </span>
                              {p.cmdline ? (
                                <span
                                  className="figures block truncate text-xs text-muted-foreground"
                                  title={p.cmdline}
                                >
                                  {p.cmdline}
                                </span>
                              ) : null}
                            </span>
                            <span className="figures text-right text-xs">
                              {r.processes!.cpuKnown ? formatPercent(p.cpuPercent) : "—"}
                              <br />
                              {formatBytes(p.memoryBytes)}
                            </span>
                            {r.endEnabled && p.startTicks && !PROTECTED.test(p.name) ? (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="text-muted-foreground hover:text-destructive md:opacity-0 md:group-hover:opacity-100 md:focus-visible:opacity-100"
                                aria-label={`End ${p.name} (pid ${p.pid})`}
                                title="End process"
                                onClick={() => setEnding(p)}
                              >
                                <CircleStop />
                              </Button>
                            ) : r.endEnabled ? (
                              <span className="size-10 md:size-9" />
                            ) : null}
                          </li>
                        ))}
                      </ul>
                    </Panel>
                  ))}
                </div>
              </div>
            ) : null}
          </CollectionGate>
        )}
      </QueryBoundary>
      <EndProcessDialog
        proc={ending}
        deviceId={id ?? ""}
        deviceName={device?.name ?? "this device"}
        onClose={() => {
          setEnding(null);
          setTimeout(() => void qc.invalidateQueries({ queryKey: ["processes", id] }), 1500);
        }}
      />
    </DevicePage>
  );
}

export function DeviceStoragePage() {
  const { id, device } = useCurrentDevice();
  const q = useStorage(id);
  return (
    <DevicePage>
      <QueryBoundary query={q}>
        {(r) => (
          <>
            <CollectionGate
              deviceId={id ?? ""}
              collection={r.metrics}
              title="Storage"
              optIn="System metrics"
              hasData={!!r.volumes}
            >
              <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
                {(r.volumes ?? []).map((v) => {
                  const f = r.forecast?.find((x) => x.mount === v.mountPoint);
                  return (
                    <StatCard
                      key={v.mountPoint}
                      label={v.mountPoint}
                      value={<span className="figures">{formatPercent(v.usagePercent)}</span>}
                      tone={
                        v.usagePercent >= 90 ? "destructive" : v.usagePercent >= 80 ? "warning" : undefined
                      }
                      hint={
                        <>
                          {formatBytes(v.usedBytes)} of {formatBytes(v.totalBytes)} · {v.filesystem ?? "?"}
                          <br />
                          {!f || f.state === "insufficient_history"
                            ? "Forecast needs about 24 h of history"
                            : f.state === "not_filling"
                              ? "Not filling"
                              : `Full in about ${Math.round(f.daysUntilFull ?? 0)} days`}
                        </>
                      }
                    />
                  );
                })}
              </div>
            </CollectionGate>
            <Panel title="Disk health" description="SMART status read by the privileged helper">
              <CollectionGate
                deviceId={id ?? ""}
                collection={r.health}
                title="Disk health"
                optIn="Disk health"
                hasData={!!r.disks}
              >
                <ul className="flex flex-col divide-y">
                  {(r.disks ?? []).map((d) => (
                    <li key={d.device} className="flex flex-col gap-1 py-3 text-[13px]">
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-semibold">
                          {d.model ?? d.device}{" "}
                          <span className="text-xs text-muted-foreground">{d.device}</span>
                        </span>
                        {!d.supported ? (
                          <ToneBadge tone="muted">Not available</ToneBadge>
                        ) : d.passed === false ? (
                          <ToneBadge tone="destructive">Failing</ToneBadge>
                        ) : (
                          <ToneBadge tone="success">Healthy</ToneBadge>
                        )}
                      </div>
                      {d.supported ? (
                        <SpecList
                          items={[
                            [
                              "Temperature",
                              d.temperatureCelsius != null ? `${d.temperatureCelsius} °C` : null,
                            ],
                            ["Power-on hours", d.powerOnHours != null ? String(d.powerOnHours) : null],
                            [
                              "Reallocated / pending sectors",
                              d.reallocatedSectors != null
                                ? `${d.reallocatedSectors} / ${d.pendingSectors ?? 0}`
                                : null,
                            ],
                            ["NVMe wear", d.percentageUsed != null ? `${d.percentageUsed}%` : null],
                            ["Media errors", d.mediaErrors != null ? String(d.mediaErrors) : null],
                          ]}
                        />
                      ) : (
                        <p className="text-xs text-muted-foreground">
                          {d.reason ?? "SMART data isn't available for this disk."}
                        </p>
                      )}
                    </li>
                  ))}
                </ul>
              </CollectionGate>
            </Panel>
          </>
        )}
      </QueryBoundary>
      {id ? <StorageMapSection key={id} device={{ id, name: device?.name ?? "this device" }} /> : null}
    </DevicePage>
  );
}

export function DeviceNetworkPage() {
  const { id } = useCurrentDevice();
  const q = useNetwork(id);
  const s = useSeries(id, ["net.rx_rate", "net.tx_rate", "diskio.read_rate", "diskio.write_rate"], "6h");
  const rx = sumSeries(s.data?.series ?? [], "net.rx_rate");
  const tx = sumSeries(s.data?.series ?? [], "net.tx_rate");
  const rd = sumSeries(s.data?.series ?? [], "diskio.read_rate");
  const wr = sumSeries(s.data?.series ?? [], "diskio.write_rate");
  return (
    <DevicePage wide>
      <QueryBoundary query={q}>
        {(r) => (
          <>
            <Panel
              title="Throughput"
              description="Last 6 hours, summed over interfaces. Rates need two samples."
            >
              <CollectionGate
                deviceId={id ?? ""}
                collection={r.throughput}
                title="Throughput"
                optIn="System metrics"
                hasData
              >
                <div className="grid gap-6 lg:grid-cols-2">
                  {rx.times.length ? (
                    <LineChart
                      label="Network"
                      times={rx.times}
                      unit="B/s"
                      height={190}
                      series={[
                        { label: "Download", values: rx.values },
                        { label: "Upload", values: tx.values },
                      ]}
                    />
                  ) : (
                    <EmptyState title="Collecting…" />
                  )}
                  {rd.times.length ? (
                    <LineChart
                      label="Disk I/O"
                      times={rd.times}
                      unit="B/s"
                      height={190}
                      series={[
                        { label: "Read", values: rd.values },
                        { label: "Write", values: wr.values },
                      ]}
                    />
                  ) : (
                    <EmptyState title="Collecting…" />
                  )}
                </div>
                {r.currentRates?.["net.rx_rate"] ? (
                  <p className="figures mt-2 text-xs text-muted-foreground">
                    Latest:{" "}
                    {Object.entries(r.currentRates["net.rx_rate"])
                      .map(([k, v]) => `${k} ↓${formatRate(v)}`)
                      .join(" · ")}
                  </p>
                ) : null}
              </CollectionGate>
            </Panel>
            <Panel title="Interfaces">
              <CollectionGate
                deviceId={id ?? ""}
                collection={r.metrics}
                title="Interfaces"
                optIn="System metrics"
                hasData={!!r.interfaces}
              >
                <ul className="flex flex-col divide-y text-[13px]">
                  {(r.interfaces ?? []).map((n) => (
                    <li key={n.name} className="flex flex-wrap items-center justify-between gap-2 py-2">
                      <span>
                        <span className="font-semibold">{n.name}</span>{" "}
                        <span className="text-muted-foreground">
                          {n.state} · {n.addresses.join(", ") || "no address"}
                        </span>
                      </span>
                      <span className="figures text-xs">
                        ↓{formatBytes(n.receivedBytes)} ↑{formatBytes(n.transmittedBytes)}
                      </span>
                    </li>
                  ))}
                </ul>
              </CollectionGate>
            </Panel>
            <Panel
              title="Listening ports"
              description="What this device is listening on. Spudshell's own port is hidden."
            >
              <CollectionGate
                deviceId={id ?? ""}
                collection={r.ports}
                title="Listening ports"
                optIn="Listening ports"
                hasData={!!r.listeners}
              >
                {(r.listeners ?? []).length === 0 ? (
                  <EmptyState title="Nothing is listening" />
                ) : (
                  <ul className="flex flex-col divide-y text-[13px]">
                    {(r.listeners ?? []).map((l) => (
                      <li
                        key={`${l.protocol}-${l.address}-${l.port}`}
                        className="flex flex-wrap items-center justify-between gap-2 py-2"
                      >
                        <span className="figures">
                          {l.protocol} {l.address}:{l.port}
                        </span>
                        <span className="flex items-center gap-2 text-xs text-muted-foreground">
                          {l.process ?? (l.ownerKnown ? "" : "owner unknown")}
                          {l.web ? <ToneBadge tone="accent">{l.web}</ToneBadge> : null}
                          {l.allInterfaces ? <ToneBadge tone="warning">all interfaces</ToneBadge> : null}
                        </span>
                      </li>
                    ))}
                  </ul>
                )}
              </CollectionGate>
            </Panel>
          </>
        )}
      </QueryBoundary>
    </DevicePage>
  );
}

export function DeviceSecurityPage() {
  const { id } = useCurrentDevice();
  const q = useSecurity(id);
  return (
    <DevicePage>
      <QueryBoundary query={q}>
        {(r) => (
          <CollectionGate
            deviceId={id ?? ""}
            collection={r.collection}
            title="Security events"
            optIn="Security events"
            hasData={!!r.summary}
          >
            {r.summary ? (
              <div className="grid gap-6 lg:grid-cols-2">
                {(
                  [
                    ["Failed sign-ins · 24 hours", r.summary.failures24h],
                    ["Failed sign-ins · 7 days", r.summary.failures7d],
                  ] as const
                ).map(([t, l]) => (
                  <Panel key={t} title={t} description="By source address">
                    {l.length === 0 ? (
                      <p className="text-[13px] text-muted-foreground">None.</p>
                    ) : (
                      <ul className="flex flex-col divide-y text-[13px]">
                        {l.map((x) => (
                          <li key={x.source} className="leader py-1.5">
                            <span className="figures">{x.source}</span>
                            <span className="figures">{x.count}</span>
                          </li>
                        ))}
                      </ul>
                    )}
                  </Panel>
                ))}
                <Panel title="Recent sign-ins" className="lg:col-span-2">
                  {r.summary.recentLogins.length === 0 ? (
                    <p className="text-[13px] text-muted-foreground">No successful sign-ins recorded.</p>
                  ) : (
                    <ul className="flex flex-col divide-y text-[13px]">
                      {r.summary.recentLogins.map((e, i) => (
                        <li key={i} className="flex flex-wrap items-center justify-between gap-2 py-1.5">
                          <span>
                            <span className="font-semibold">{e.user}</span> from{" "}
                            <span className="figures">{e.source}</span> {e.method ? `via ${e.method}` : ""}
                          </span>
                          <RelTime value={fromUnix(e.time)} />
                        </li>
                      ))}
                    </ul>
                  )}
                </Panel>
              </div>
            ) : null}
          </CollectionGate>
        )}
      </QueryBoundary>
    </DevicePage>
  );
}

export function DeviceNotesPage() {
  const { id } = useCurrentDevice();
  const q = useNotes(id);
  const qc = useQueryClient();
  const [text, setText] = useState("");
  const [loaded, setLoaded] = useState(false);
  useEffect(() => {
    if (q.data && !loaded) {
      setText(q.data.text);
      setLoaded(true);
    }
  }, [q.data, loaded]);
  const dirty = loaded && q.data !== undefined && text !== q.data.text;
  useDirty("notes", dirty);
  return (
    <DevicePage>
      <Panel
        title="Notes"
        description="Plain text, stored on this device. Anything you type here is visible to anyone who can open this dashboard."
        actions={
          <Button
            disabled={!dirty}
            onClick={async () => {
              try {
                await api.saveNotes(id!, text);
                toast.success("Notes saved");
                void qc.invalidateQueries({ queryKey: ["notes", id] });
              } catch (e) {
                toast.error((e as Error).message);
              }
            }}
          >
            Save
          </Button>
        }
      >
        <textarea
          aria-label="Notes"
          value={text}
          onChange={(e) => setText(e.target.value)}
          maxLength={20000}
          rows={14}
          className="w-full rounded-md border border-input bg-card p-3 text-[13px] focus-visible:outline-2 focus-visible:outline-ring"
        />
        <p className="figures mt-1 text-xs text-muted-foreground">
          {text.length} / 20000
          {q.data?.updatedAt ? (
            <>
              {" "}
              · saved <RelTime value={fromUnix(Number(q.data.updatedAt))} />
            </>
          ) : null}
        </p>
      </Panel>
    </DevicePage>
  );
}

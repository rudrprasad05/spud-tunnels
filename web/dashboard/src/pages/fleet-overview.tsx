import { useMemo, useState } from "react";
import { useNavigate } from "react-router";
import type { ColumnDef } from "@tanstack/react-table";
import { useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  AlertTriangle,
  BellRing,
  CheckCircle2,
  MoreHorizontal,
  Plus,
  Power,
  RefreshCw,
  Server,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { DataTable, type TableFilter } from "@/components/kana/data-table";
import { DEVICE_ICONS, DeviceAvatar, iconFromFile } from "@/components/kana/device-avatar";
import { ErrorBanner, LoadingRows, Page, PageHeader, Panel, StatCard } from "@/components/kana/page";
import { StatusBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import * as api from "@/lib/api";
import type { ManagedDevice } from "@/lib/api";
import { formatPercent, fromUnix, osArch, versionLabel } from "@/lib/format";
import { devicePath, setLastDevice } from "@/lib/nav";
import { useDevices } from "@/lib/queries";
import { deviceStatus } from "@/lib/status";
import { cn } from "@/lib/utils";

type Exception = { device: ManagedDevice; reason: string; tone: "warning" | "destructive" };

function exceptionsOf(devices: ManagedDevice[]): Exception[] {
  const out: Exception[] = [];
  for (const d of devices) {
    if (d.reachability === "offline") out.push({ device: d, reason: "Offline", tone: "destructive" });
    else if (d.reachability === "stale")
      out.push({ device: d, reason: "Not reporting (stale data)", tone: "warning" });
    else if (d.reachability === "unreachable")
      out.push({ device: d, reason: "Unreachable from this hub", tone: "warning" });
    if (d.versionSkew) out.push({ device: d, reason: d.skewNote ?? "Version skew", tone: "warning" });
    if (d.counts.incidentsCritical > 0)
      out.push({ device: d, reason: `${d.counts.incidentsCritical} critical alert(s)`, tone: "destructive" });
    else if (d.counts.incidentsFiring > 0)
      out.push({ device: d, reason: `${d.counts.incidentsFiring} active alert(s)`, tone: "warning" });
    if ((d.counts.failedUnits ?? 0) > 0)
      out.push({ device: d, reason: `${d.counts.failedUnits} failed unit(s)`, tone: "destructive" });
    if ((d.counts.containersDown ?? 0) > 0)
      out.push({ device: d, reason: `${d.counts.containersDown} container(s) not running`, tone: "warning" });
    if ((d.counts.failingChecks ?? 0) > 0)
      out.push({ device: d, reason: `${d.counts.failingChecks} failing check(s)`, tone: "destructive" });
    if ((d.storageUsagePercent ?? 0) >= 90)
      out.push({
        device: d,
        reason: `Storage nearly full (${formatPercent(d.storageUsagePercent)})`,
        tone: "destructive",
      });
  }
  return out;
}

const pct = (v: number | null) => <span className="figures">{v == null ? "—" : `${v.toFixed(0)}%`}</span>;
const sum = (ds: ManagedDevice[], f: (d: ManagedDevice) => number | null | undefined) =>
  ds.reduce((a, d) => a + (f(d) ?? 0), 0);

function AddDevice({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [code, setCode] = useState<Awaited<ReturnType<typeof api.createPairingCode>> | null>(null);
  const [busy, setBusy] = useState(false);
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) setCode(null);
        onOpenChange(o);
      }}
    >
      <DialogContent>
        <DialogTitle>Add a device</DialogTitle>
        <DialogDescription>
          Pair another computer with this one. The code works once and expires in 15 minutes.
        </DialogDescription>
        {code ? (
          <div className="flex flex-col gap-3 text-[13px]">
            <p className="figures rounded-md bg-muted p-3 text-center text-xl tracking-wider">{code.code}</p>
            <p>
              On the new device, install Spudshell and run{" "}
              <code className="figures rounded bg-muted px-1">
                spudshell join {code.joinAddresses[0] ?? "&lt;this-address&gt;:7443"}
              </code>
              , then type the code when asked.
            </p>
            <p className="text-muted-foreground">
              Expires <RelTime value={fromUnix(code.expiresAt)} />. This device's key fingerprint — compare it
              with what the new device shows: <span className="figures">{code.fingerprint}</span>
            </p>
          </div>
        ) : (
          <Button
            disabled={busy}
            onClick={async () => {
              setBusy(true);
              try {
                setCode(await api.createPairingCode());
              } catch (e) {
                toast.error((e as Error).message);
              } finally {
                setBusy(false);
              }
            }}
          >
            {busy ? "Creating…" : "Create pairing code"}
          </Button>
        )}
      </DialogContent>
    </Dialog>
  );
}

function RenameDialog({ device, onClose }: { device: ManagedDevice | null; onClose: () => void }) {
  const [name, setName] = useState("");
  const [key, setKey] = useState<string | null>(null);
  const qc = useQueryClient();
  if (device && key !== device.id) {
    setKey(device.id);
    setName(device.name);
  }
  if (!device && key) setKey(null);
  return (
    <Dialog open={!!device} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogTitle>Rename device</DialogTitle>
        <DialogDescription>The name is shared with every device in the fleet.</DialogDescription>
        <form
          className="flex flex-col gap-3"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              await api.renameDevice(device!.id, name);
              toast.success("Renamed");
              void qc.invalidateQueries({ queryKey: ["devices"] });
              onClose();
            } catch (x) {
              toast.error((x as Error).message);
            }
          }}
        >
          <Label htmlFor="rn">Name</Label>
          <Input id="rn" value={name} onChange={(e) => setName(e.target.value)} maxLength={40} autoFocus />
          <Button type="submit" disabled={!name.trim()}>
            Save
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Icons ride in the fleet-shared peer record, so the server caps them (24 KB). */
const MAX_ICON_BYTES = 24 * 1024;

function IconDialog({ device, onClose }: { device: ManagedDevice | null; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  const qc = useQueryClient();
  const save = async (icon: string, done: string) => {
    setBusy(true);
    try {
      await api.setDeviceIcon(device!.id, icon);
      toast.success(done);
      void qc.invalidateQueries({ queryKey: ["devices"] });
      onClose();
    } catch (x) {
      toast.error((x as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const current = device?.icon ?? "";
  return (
    <Dialog open={!!device} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogTitle>Icon for {device?.name}</DialogTitle>
        <DialogDescription>
          Pick an icon or upload a picture. It is shared with every device in the fleet.
        </DialogDescription>
        <div className="grid grid-cols-6 gap-2" role="radiogroup" aria-label="Preset icons">
          {Object.entries(DEVICE_ICONS).map(([key, { label }]) => {
            const value = `preset:${key}`;
            return (
              <button
                key={key}
                type="button"
                role="radio"
                aria-checked={current === value}
                title={label}
                disabled={busy}
                onClick={() => void save(value, "Icon changed")}
                className={cn(
                  "flex flex-col items-center gap-1 rounded-md border p-1.5 text-[10px] text-muted-foreground hover:bg-muted/50",
                  current === value && "border-primary bg-muted/50 text-foreground",
                )}
              >
                <DeviceAvatar name={label} icon={value} className="size-8" />
                <span className="w-full truncate text-center">{label}</span>
              </button>
            );
          })}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button asChild variant="outline" disabled={busy}>
            <label className="cursor-pointer">
              Upload image…
              <input
                type="file"
                accept="image/png,image/jpeg,image/webp,image/gif,image/bmp"
                className="sr-only"
                disabled={busy}
                onChange={async (e) => {
                  const file = e.target.files?.[0];
                  e.target.value = "";
                  if (!file) return;
                  let url: string;
                  try {
                    url = await iconFromFile(file);
                  } catch {
                    toast.error("That file could not be read as an image");
                    return;
                  }
                  if (((url.length - url.indexOf(",") - 1) * 3) / 4 > MAX_ICON_BYTES) {
                    toast.error("That image is too detailed to store; try a simpler one");
                    return;
                  }
                  await save(url, "Icon uploaded");
                }}
              />
            </label>
          </Button>
          {current ? (
            <Button variant="ghost" disabled={busy} onClick={() => void save("", "Icon removed")}>
              Use initials
            </Button>
          ) : null}
          {current.startsWith("data:") && device ? (
            <span className="ml-auto flex items-center gap-2 text-xs text-muted-foreground">
              Current
              <DeviceAvatar name={device.name} icon={current} />
            </span>
          ) : null}
        </div>
      </DialogContent>
    </Dialog>
  );
}

function RemoveDialog({ device, onClose }: { device: ManagedDevice | null; onClose: () => void }) {
  const [typed, setTyped] = useState("");
  const qc = useQueryClient();
  return (
    <Dialog
      open={!!device}
      onOpenChange={(o) => {
        if (!o) {
          setTyped("");
          onClose();
        }
      }}
    >
      <DialogContent>
        <DialogTitle>Remove {device?.name}?</DialogTitle>
        <DialogDescription>
          Its key is rejected by every device in the fleet. To use it again it must be paired from scratch.
        </DialogDescription>
        <Label htmlFor="rm">
          Type <span className="figures">{device?.name}</span> to confirm
        </Label>
        <Input id="rm" value={typed} onChange={(e) => setTyped(e.target.value)} autoComplete="off" />
        <Button
          variant="destructive"
          disabled={typed !== device?.name}
          onClick={async () => {
            try {
              await api.removeDevice(device!.id);
              toast.success("Device removed");
              void qc.invalidateQueries({ queryKey: ["devices"] });
              setTyped("");
              onClose();
            } catch (e) {
              toast.error((e as Error).message);
            }
          }}
        >
          Remove device
        </Button>
      </DialogContent>
    </Dialog>
  );
}

export function FleetOverviewPage() {
  const q = useDevices();
  const nav = useNavigate();
  const devices = useMemo(() => q.data ?? [], [q.data]);
  const [add, setAdd] = useState(false);
  const [rename, setRename] = useState<ManagedDevice | null>(null);
  const [iconFor, setIconFor] = useState<ManagedDevice | null>(null);
  const [remove, setRemove] = useState<ManagedDevice | null>(null);
  const online = devices.filter((d) => d.reachability === "online").length;
  const exceptions = useMemo(() => exceptionsOf(devices), [devices]);
  const open = (d: ManagedDevice) => {
    setLastDevice(d.id);
    nav(devicePath(d.id));
  };

  const columns = useMemo<ColumnDef<ManagedDevice, unknown>[]>(
    () => [
      {
        id: "name",
        accessorFn: (d) => d.name,
        header: "Device",
        cell: ({ row }) => (
          <span className="flex items-center gap-2.5">
            <DeviceAvatar name={row.original.name} icon={row.original.icon} className="size-7" />
            <span className="min-w-0">
              <span className="block truncate font-semibold">
                {row.original.name}
                {row.original.isHub ? (
                  <span className="ml-2 text-[11px] text-muted-foreground">this hub</span>
                ) : null}
              </span>
              <span className="block truncate text-xs text-muted-foreground">{row.original.hostname}</span>
            </span>
          </span>
        ),
      },
      {
        id: "status",
        accessorFn: (d) => d.reachability,
        header: "Status",
        cell: ({ row }) => <StatusBadge status={deviceStatus(row.original)} />,
      },
      {
        id: "os",
        accessorFn: (d) => osArch(d.os, d.architecture),
        header: "OS / arch",
        cell: ({ getValue }) => <span className="figures text-xs">{getValue() as string}</span>,
      },
      {
        id: "cpu",
        accessorFn: (d) => d.cpuUsagePercent ?? -1,
        header: "CPU",
        cell: ({ row }) => pct(row.original.cpuUsagePercent),
      },
      {
        id: "mem",
        accessorFn: (d) => d.memoryUsagePercent ?? -1,
        header: "Memory",
        cell: ({ row }) => pct(row.original.memoryUsagePercent),
      },
      {
        id: "disk",
        accessorFn: (d) => d.storageUsagePercent ?? -1,
        header: "Storage",
        cell: ({ row }) => pct(row.original.storageUsagePercent),
      },
      {
        id: "seen",
        accessorFn: (d) => d.lastSeenAt ?? 0,
        header: "Last seen",
        cell: ({ row }) =>
          row.original.lastSeenAt ? (
            <RelTime value={fromUnix(row.original.lastSeenAt)} />
          ) : (
            <span className="text-muted-foreground">never</span>
          ),
      },
      {
        id: "version",
        accessorFn: (d) => d.agentVersion ?? "",
        header: "Version",
        cell: ({ row }) => (
          <span className="figures text-xs">{versionLabel(row.original.agentVersion) ?? "—"}</span>
        ),
      },
      {
        id: "menu",
        header: "",
        cell: ({ row }) =>
          row.original.isHub ? null : (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`${row.original.name} actions`}
                  onClick={(e) => e.stopPropagation()}
                >
                  <MoreHorizontal />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem onSelect={() => setRename(row.original)}>Rename</DropdownMenuItem>
                <DropdownMenuItem onSelect={() => setIconFor(row.original)}>Change icon</DropdownMenuItem>
                <DropdownMenuItem data-variant="destructive" onSelect={() => setRemove(row.original)}>
                  Remove from fleet
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          ),
      },
    ],
    [],
  );
  const filters = useMemo<TableFilter<ManagedDevice>[]>(
    () => [
      {
        key: "status",
        label: "Status",
        options: ["online", "unreachable", "stale", "offline"].map((s) => ({
          value: s,
          label: s[0].toUpperCase() + s.slice(1),
        })),
        match: (d, v) => d.reachability === v,
      },
      {
        key: "os",
        label: "OS",
        options: [...new Set(devices.map((d) => d.os).filter(Boolean) as string[])].map((o) => ({
          value: o,
          label: o,
        })),
        match: (d, v) => d.os === v,
      },
    ],
    [devices],
  );

  const alerts = sum(devices, (d) => d.counts.incidentsFiring);
  const pending = sum(devices, (d) => d.counts.pendingUpdates);
  const reboots = devices.filter((d) => d.counts.rebootRequired).length;
  const unknownUpdates = devices.filter((d) => d.counts.pendingUpdates == null).length;

  return (
    <Page wide>
      <PageHeader
        eyebrow="Fleet"
        title="Fleet overview"
        description={`${devices.length} paired ${devices.length === 1 ? "device" : "devices"}`}
        actions={
          <Button onClick={() => setAdd(true)}>
            <Plus /> Add device
          </Button>
        }
      />
      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <StatCard
          label="Devices online"
          icon={<Server />}
          value={
            q.isPending ? (
              "…"
            ) : (
              <span className="figures">
                {online}
                <span className="text-muted-foreground">/{devices.length}</span>
              </span>
            )
          }
          tone={devices.length && online < devices.length ? "warning" : "success"}
          hint={devices.length - online > 0 ? `${devices.length - online} need attention` : "All reporting"}
        />
        <StatCard
          label="Active alerts"
          icon={<BellRing />}
          value={<span className="figures">{alerts}</span>}
          tone={alerts ? "warning" : undefined}
          hint="From each device's own evaluation"
          onClick={() => nav("/fleet/alerts")}
        />
        <StatCard
          label="Updates pending"
          icon={<RefreshCw />}
          value={<span className="figures">{pending}</span>}
          hint={unknownUpdates ? `${unknownUpdates} device(s) don't report it` : "OS packages"}
          onClick={() => nav("/fleet/updates")}
        />
        <StatCard
          label="Reboots required"
          icon={<Power />}
          value={<span className="figures">{reboots}</span>}
          hint="Per OS status"
        />
      </div>
      {q.isError && !q.data ? (
        <ErrorBanner
          title="Can't load the fleet"
          message={q.error.message}
          onRetry={() => void q.refetch()}
        />
      ) : null}
      <Panel
        title="Exceptions"
        description="Things that need attention first"
        updatedAt={q.dataUpdatedAt}
        stale={q.isError}
      >
        {q.isPending ? (
          <LoadingRows rows={2} />
        ) : exceptions.length === 0 ? (
          <div className="flex items-center gap-2 text-[13px] text-success">
            <CheckCircle2 className="size-4" aria-hidden /> Nothing needs attention.
          </div>
        ) : (
          <ul className="flex flex-col divide-y">
            {exceptions.map((e, i) => (
              <li key={i}>
                <button
                  type="button"
                  onClick={() => open(e.device)}
                  className="flex min-h-11 w-full items-center gap-3 py-2 text-left hover:bg-muted/40"
                >
                  <AlertTriangle
                    className={cn(
                      "size-4 shrink-0",
                      e.tone === "destructive" ? "text-destructive" : "text-warning",
                    )}
                    aria-hidden
                  />
                  <span className="font-semibold">{e.device.name}</span>
                  <span className="min-w-0 flex-1 truncate text-muted-foreground">{e.reason}</span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </Panel>
      <Panel title="Devices" bodyClassName="min-w-0">
        {q.isPending ? (
          <LoadingRows />
        ) : (
          <DataTable
            label="Devices"
            columns={columns}
            data={devices}
            getRowId={(d) => d.id}
            searchText={(d) => `${d.name} ${d.hostname ?? ""} ${d.os ?? ""}`}
            searchPlaceholder="Search devices…"
            filters={filters}
            onRowClick={open}
            onRefresh={() => void q.refetch()}
            refreshing={q.isFetching}
            empty={{ title: "No devices yet", description: "Use Add device to pair another computer." }}
            renderCard={(d) => (
              <div className="flex flex-col gap-2">
                <div className="flex items-center gap-2.5">
                  <DeviceAvatar name={d.name} icon={d.icon} />
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-semibold">{d.name}</div>
                    <div className="figures text-xs text-muted-foreground">
                      {osArch(d.os, d.architecture)}
                    </div>
                  </div>
                  <StatusBadge status={deviceStatus(d)} />
                </div>
                <div className="figures flex gap-4 text-xs text-muted-foreground">
                  <span>CPU {d.cpuUsagePercent == null ? "—" : `${d.cpuUsagePercent.toFixed(0)}%`}</span>
                  <span>
                    Mem {d.memoryUsagePercent == null ? "—" : `${d.memoryUsagePercent.toFixed(0)}%`}
                  </span>
                  <span>
                    Disk {d.storageUsagePercent == null ? "—" : `${d.storageUsagePercent.toFixed(0)}%`}
                  </span>
                </div>
              </div>
            )}
          />
        )}
      </Panel>
      <AddDevice open={add} onOpenChange={setAdd} />
      <RenameDialog device={rename} onClose={() => setRename(null)} />
      <IconDialog device={iconFor} onClose={() => setIconFor(null)} />
      <RemoveDialog device={remove} onClose={() => setRemove(null)} />
    </Page>
  );
}

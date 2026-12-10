import { useCallback, useMemo } from "react";
import { useNavigate } from "react-router";
import type { ColumnDef } from "@tanstack/react-table";
import { AlertTriangle, BellRing, CheckCircle2, Power, RefreshCw, Server } from "lucide-react";
import { DataTable, type TableFilter } from "@/components/kana/data-table";
import { Initials } from "@/components/kana/initials";
import { DummyBanner } from "@/components/kana/dummy";
import { ErrorBanner, LoadingRows, Page, PageHeader, Panel, StatCard } from "@/components/kana/page";
import { StatusBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { getAlerts, getFleetUpdates, getOsStatus, type ManagedDevice } from "@/lib/api";
import { formatPercent, osArch, versionLabel } from "@/lib/format";
import { devicePath, setLastDevice } from "@/lib/nav";
import { useDevices, useFixture } from "@/lib/queries";
import { activeMaintenance, useMaintenanceMap } from "@/lib/maintenance";
import { deviceStatus, maintenanceStatus } from "@/lib/status";
import { cn } from "@/lib/utils";

type Exception = { device: ManagedDevice; reason: string; tone: "warning" | "destructive" };

function exceptionsOf(devices: ManagedDevice[]): Exception[] {
  const out: Exception[] = [];
  for (const d of devices) {
    if (d.status === "offline" || d.status === "error")
      out.push({
        device: d,
        reason: d.status === "error" ? "Reports an error (or was revoked)" : "Offline",
        tone: "destructive",
      });
    else if (d.stale) out.push({ device: d, reason: "Data is stale", tone: "warning" });
    else if (d.status === "degraded") out.push({ device: d, reason: "Degraded", tone: "warning" });
    if ((d.cpuUsagePercent ?? 0) >= 85)
      out.push({ device: d, reason: `High CPU (${formatPercent(d.cpuUsagePercent)})`, tone: "warning" });
    if ((d.memoryUsagePercent ?? 0) >= 90)
      out.push({
        device: d,
        reason: `High memory (${formatPercent(d.memoryUsagePercent)})`,
        tone: "warning",
      });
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

export function FleetOverviewPage() {
  const q = useDevices();
  const nav = useNavigate();
  const map = useMaintenanceMap();
  const alerts = useFixture(["alerts"], getAlerts);
  const fleetUpdates = useFixture(["fleet-updates"], getFleetUpdates);
  const os = useFixture(["os", "fleet"], () => getOsStatus(""));
  const devices = useMemo(() => q.data ?? [], [q.data]);
  const statusOf = useCallback(
    (d: ManagedDevice) => {
      const m = activeMaintenance(map, d);
      return m ? maintenanceStatus(m.label) : deviceStatus(d);
    },
    [map],
  );
  const online = devices.filter((d) => d.status === "online" && !d.stale).length;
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
            <Initials name={row.original.name} className="size-7" />
            <span className="min-w-0">
              <span className="block truncate font-semibold">{row.original.name}</span>
              <span className="block truncate text-xs text-muted-foreground">{row.original.hostname}</span>
            </span>
          </span>
        ),
      },
      {
        id: "status",
        accessorFn: (d) => d.status,
        header: "Status",
        cell: ({ row }) => <StatusBadge status={statusOf(row.original)} />,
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
        accessorFn: (d) => d.lastSeenAt ?? "",
        header: "Last seen",
        cell: ({ row }) =>
          row.original.lastSeenAt ? (
            <RelTime value={row.original.lastSeenAt} />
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
    ],
    [statusOf],
  );

  const filters = useMemo<TableFilter<ManagedDevice>[]>(
    () => [
      {
        key: "status",
        label: "Status",
        options: ["online", "degraded", "offline", "error", "provisioning", "enrolled"].map((s) => ({
          value: s,
          label: s[0].toUpperCase() + s.slice(1),
        })),
        match: (d, v) => d.status === v,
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

  const activeAlerts = (alerts.data ?? []).filter((a) => !a.muted).length;
  const pending = (fleetUpdates.data ?? []).filter(
    (u) => u.state === "pending" || u.state === "failed",
  ).length;

  return (
    <Page wide>
      <PageHeader
        eyebrow="Fleet"
        title="Fleet overview"
        description={`${devices.length} paired ${devices.length === 1 ? "device" : "devices"}`}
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
          value={<span className="figures">{activeAlerts}</span>}
          tone={activeAlerts ? "warning" : undefined}
          hint="Sample data"
          onClick={() => nav("/fleet/alerts")}
        />
        <StatCard
          label="Updates pending"
          icon={<RefreshCw />}
          value={<span className="figures">{pending}</span>}
          hint="Sample data"
          onClick={() => nav("/fleet/updates")}
        />
        <StatCard
          label="Reboots required"
          icon={<Power />}
          value={<span className="figures">{os.data?.rebootRequired ? 1 : 0}</span>}
          hint="Sample data"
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
            <CheckCircle2 className="size-4" aria-hidden /> No offline, stale or resource-pressure devices.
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
        <div className="mt-4 flex flex-col gap-2 border-t border-dashed pt-4">
          <DummyBanner>failing containers and services, failed updates</DummyBanner>
          <ul className="text-[13px] text-muted-foreground">
            {(alerts.data ?? [])
              .filter((a) => !a.muted)
              .map((a) => (
                <li key={a.id}>
                  <span className="font-semibold text-foreground">{a.deviceName}</span> · {a.message}
                </li>
              ))}
          </ul>
        </div>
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
            searchText={(d) => `${d.name} ${d.hostname} ${d.os ?? ""} ${d.overlayIp ?? ""}`}
            searchPlaceholder="Search devices…"
            filters={filters}
            onRowClick={open}
            onRefresh={() => void q.refetch()}
            refreshing={q.isFetching}
            empty={{
              title: "No devices paired yet",
              description: "Devices appear here once they join this network.",
            }}
            renderCard={(d) => (
              <div className="flex flex-col gap-2">
                <div className="flex items-center gap-2.5">
                  <Initials name={d.name} />
                  <div className="min-w-0 flex-1">
                    <div className="truncate font-semibold">{d.name}</div>
                    <div className="figures text-xs text-muted-foreground">
                      {osArch(d.os, d.architecture)}
                    </div>
                  </div>
                  <StatusBadge status={statusOf(d)} />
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
    </Page>
  );
}

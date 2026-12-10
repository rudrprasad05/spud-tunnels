import { DevicePage } from "@/components/kana/device-page";
import { LoadingRows, Panel } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { RelTime } from "@/components/kana/time";
import { useCurrentDevice } from "@/hooks/use-device";
import { formatBytes, formatUptime, versionLabel } from "@/lib/format";
import { primaryStorage } from "@/lib/metrics";
import { useDeviceMetrics, useSystemInfo } from "@/lib/queries";

export function DeviceDiagnosticsPage() {
  const { id, device } = useCurrentDevice();
  const info = useSystemInfo();
  const m = useDeviceMetrics(id);
  const t = m.data ?? device?.metrics;
  const store = primaryStorage(t);
  return (
    <DevicePage>
      <div className="grid gap-6 lg:grid-cols-2">
        <Panel
          title="Agent"
          description="From /api/v1/system/info (the hub you are viewing through)"
          updatedAt={info.dataUpdatedAt}
          stale={info.isError}
        >
          {info.isPending ? (
            <LoadingRows rows={4} />
          ) : info.isError ? (
            <p className="text-[13px] text-muted-foreground">
              System info isn't available: {info.error.message}
            </p>
          ) : (
            <SpecList
              items={[
                ["Application", info.data.application],
                ["Hub version", info.data.version],
                ["Build commit", info.data.build_commit],
                ["Build time", info.data.build_time],
                ["Environment", info.data.environment],
              ]}
            />
          )}
        </Panel>
        <Panel
          title="This device"
          description="Reported by its agent"
          updatedAt={m.dataUpdatedAt}
          stale={m.isError}
        >
          <SpecList
            items={[
              ["Agent version", versionLabel(device?.agentVersion)],
              ["Device ID", device?.id ?? null],
              ["Hostname", t?.hostname ?? device?.hostname ?? null],
              ["Kernel", t?.kernel ?? device?.kernel ?? null],
              ["Architecture", t?.architecture ?? device?.architecture ?? null],
              ["Uptime", formatUptime(t?.uptimeSeconds ?? device?.uptimeSeconds)],
              ["Overlay address", t?.overlayIp ?? device?.overlayIp ?? null],
              ["Last seen", device?.lastSeenAt ? <RelTime key="s" value={device.lastSeenAt} /> : "never"],
              ["Last report", t?.collectedAt ? <RelTime key="c" value={t.collectedAt} /> : "none yet"],
            ]}
          />
        </Panel>
        <Panel title="Hardware">
          <SpecList
            items={[
              ["CPU", t?.cpu.model ?? null],
              ["Cores", t ? `${t.cpu.physicalCores ?? "?"} physical / ${t.cpu.logicalCores} logical` : null],
              ["Memory", t ? formatBytes(t.memory.totalBytes) : null],
              ["Primary volume", store ? `${store.mountPoint} · ${formatBytes(store.totalBytes)}` : null],
            ]}
          />
        </Panel>
        <Panel title="Network interfaces">
          {t?.network?.length ? (
            <ul className="flex flex-col gap-3">
              {t.network.map((n) => (
                <li key={n.name}>
                  <SpecList items={[[n.name, `${n.state} · ${n.addresses.join(", ") || "no address"}`]]} />
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-[13px] text-muted-foreground">No interfaces reported yet.</p>
          )}
        </Panel>
      </div>
    </DevicePage>
  );
}

import { CheckCircle2, Power } from "lucide-react";
import { DevicePage } from "@/components/kana/device-page";
import { CollectionGate, QueryBoundary } from "@/components/kana/collection";
import { Panel, StatCard } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { ToneBadge } from "@/components/kana/status";
import { useCurrentDevice } from "@/hooks/use-device";
import { useOsStatus } from "@/lib/queries";

const yn = (v: boolean | null | undefined, yes: string, no: string) => (v == null ? "Unknown" : v ? yes : no);

export function DeviceOsPage() {
  const { id, device } = useCurrentDevice();
  const q = useOsStatus(id);
  return (
    <DevicePage>
      <Panel title="Operating system" description="Reported by the device">
        <SpecList
          items={[
            ["OS", `${device?.os ?? "—"} ${device?.osVersion ?? ""}`],
            ["Kernel", device?.kernel ?? null],
            ["Architecture", device?.architecture ?? null],
            ["Hostname", device?.hostname ?? null],
          ]}
        />
      </Panel>
      <QueryBoundary query={q}>
        {(r) => (
          <CollectionGate
            deviceId={id ?? ""}
            collection={r.collection}
            title="OS update status"
            optIn="OS update status"
            hasData={!!r.status}
          >
            {r.status ? (
              <>
                <div className="grid grid-cols-2 gap-4 lg:grid-cols-3">
                  <StatCard
                    label="Pending updates"
                    value={<span className="figures">{r.status.pendingUpdates ?? "Unknown"}</span>}
                    hint={
                      r.status.securityUpdates != null
                        ? `${r.status.securityUpdates} security`
                        : r.status.packagesNote
                    }
                    tone={r.status.securityUpdates ? "warning" : undefined}
                  />
                  <StatCard
                    label="Reboot required"
                    icon={<Power />}
                    value={yn(r.status.rebootRequired, "Yes", "No")}
                    tone={
                      r.status.rebootRequired
                        ? "warning"
                        : r.status.rebootRequired === false
                          ? "success"
                          : undefined
                    }
                    hint={r.status.rebootNote}
                  />
                  <StatCard
                    label="Clock"
                    icon={<CheckCircle2 />}
                    value={yn(r.status.ntpSynced, "Synced", "Not synced")}
                    tone={
                      r.status.ntpSynced ? "success" : r.status.ntpSynced === false ? "warning" : undefined
                    }
                    hint={r.status.timezone}
                  />
                </div>
                <Panel
                  title="Available updates"
                  description={`Package manager: ${r.status.packageManager}. Spudshell reads the package cache only; it never refreshes it or installs anything.`}
                >
                  {r.status.packages.length === 0 ? (
                    <p className="text-[13px] text-muted-foreground">
                      {r.status.packagesNote ?? "No updates are waiting."}
                    </p>
                  ) : (
                    <ul className="flex flex-col divide-y">
                      {r.status.packages.slice(0, 100).map((p) => (
                        <li key={p.name} className="flex items-center justify-between gap-3 py-2 text-[13px]">
                          <span className="min-w-0 truncate font-semibold">{p.name}</span>
                          <span className="flex items-center gap-2">
                            <span className="figures text-xs text-muted-foreground">{p.available}</span>
                            {p.security ? <ToneBadge tone="warning">security</ToneBadge> : null}
                          </span>
                        </li>
                      ))}
                    </ul>
                  )}
                </Panel>
              </>
            ) : null}
          </CollectionGate>
        )}
      </QueryBoundary>
    </DevicePage>
  );
}

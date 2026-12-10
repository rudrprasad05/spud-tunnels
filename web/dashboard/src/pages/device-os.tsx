import { CheckCircle2, Power } from "lucide-react";
import { DevicePage } from "@/components/kana/device-page";
import { DummyZone } from "@/components/kana/dummy";
import { LoadingRows, Panel, StatCard } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { RelTime } from "@/components/kana/time";
import { useCurrentDevice } from "@/hooks/use-device";
import { getOsStatus } from "@/lib/api";
import { useFixture } from "@/lib/queries";

export function DeviceOsPage() {
  const { id, device } = useCurrentDevice();
  const q = useFixture(["os", id ?? ""], () => getOsStatus(id ?? ""));
  const s = q.data;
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
      <DummyZone note="Update and reboot status isn't collected yet.">
        {q.isPending || !s ? (
          <LoadingRows rows={3} />
        ) : (
          <>
            <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
              <StatCard
                label="Pending updates"
                value={<span className="figures">{s.pendingUpdates}</span>}
                hint={`${s.securityUpdates} security`}
                tone={s.securityUpdates ? "warning" : undefined}
              />
              <StatCard
                label="Reboot required"
                icon={<Power />}
                value={s.rebootRequired ? "Yes" : "No"}
                tone={s.rebootRequired ? "warning" : "success"}
              />
              <StatCard
                label="Clock"
                icon={<CheckCircle2 />}
                value={s.ntpSynced ? "Synced" : "Drifting"}
                tone={s.ntpSynced ? "success" : "warning"}
                hint={s.timezone}
              />
              <StatCard label="Logged-in users" value={<span className="figures">{s.users}</span>} />
            </div>
            <Panel title="Boot">
              <SpecList
                items={[
                  ["Last boot", <RelTime key="b" value={s.lastBoot} />],
                  ["Time zone", s.timezone],
                ]}
              />
            </Panel>
          </>
        )}
      </DummyZone>
    </DevicePage>
  );
}

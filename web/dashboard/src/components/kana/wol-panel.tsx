import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Switch } from "@/components/ui/switch";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Panel } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import * as api from "@/lib/api";
import type { WoLIface } from "@/lib/api";

function supportBadge(i: WoLIface) {
  if (!i.status) return <ToneBadge tone="muted">Unknown</ToneBadge>;
  if (i.status.enabled) return <ToneBadge tone="success">Armed</ToneBadge>;
  if (i.status.supported) return <ToneBadge tone="outline">Can wake</ToneBadge>;
  return <ToneBadge tone="muted">Can't wake</ToneBadge>;
}

/** Device settings: arm this device's network card for Wake-on-LAN. */
export function WoLPanel({ id }: { id: string }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["wol", id], queryFn: () => api.getDeviceWoL(id) });
  const [picked, setPicked] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const d = q.data;
  const ifs = d?.interfaces ?? [];
  const firstCapable = ifs.find((i) => i.status?.supported)?.name ?? ifs[0]?.name ?? "";
  const iface = picked ?? (d?.enabledIface || firstCapable);
  const on = !!d?.enabledIface;
  const current = ifs.find((i) => i.name === d?.enabledIface);

  const apply = async (enabled: boolean, name: string) => {
    setBusy(true);
    try {
      await api.setDeviceWoL(id, enabled, name);
      toast.success(enabled ? `Wake-on-LAN on (${name})` : "Wake-on-LAN off");
      void qc.invalidateQueries({ queryKey: ["wol", id] });
      void qc.invalidateQueries({ queryKey: ["devices"] });
      void qc.invalidateQueries({ queryKey: ["wol-fleet"] });
      setPicked(null);
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };

  return (
    <Panel
      title="Wake-on-LAN"
      description="Lets other devices in the fleet power this one on while it sleeps or is shut down. The wake packet is sent by an awake device on the same LAN; it can't travel over Tailscale."
    >
      {q.isPending ? (
        <p className="text-xs text-muted-foreground">Reading network cards…</p>
      ) : q.isError ? (
        <p className="text-xs text-destructive">{(q.error as Error).message}</p>
      ) : ifs.length === 0 ? (
        <p className="text-[13px] text-muted-foreground">
          This device has no LAN interface with a private IPv4 address, so it can't be woken over the network.
        </p>
      ) : (
        <>
          <div className="flex items-center justify-between gap-3 text-[13px]">
            <span>
              <span className="font-semibold">Allow waking this device</span>
              <span className="block text-xs text-muted-foreground">
                Arms the network card with ethtool and keeps it armed after reboots.
              </span>
            </span>
            <Switch
              checked={on}
              disabled={busy || !d?.helper}
              aria-label="Allow waking this device"
              onCheckedChange={(v) => void apply(v, v ? iface : (d?.enabledIface ?? ""))}
            />
          </div>
          {!d?.helper ? (
            <p className="mt-2 text-xs text-warning">
              The privileged helper isn't running on this device, so the network card can't be configured.
            </p>
          ) : null}
          <div className="mt-4 flex items-center justify-between gap-3 text-[13px]">
            <span>
              <span className="font-semibold">Network card</span>
              <span className="block text-xs text-muted-foreground">
                Use the wired card the device sleeps on.
              </span>
            </span>
            <Select
              value={iface}
              disabled={busy}
              onValueChange={(v) => {
                setPicked(v);
                if (on && v !== d?.enabledIface) void apply(true, v);
              }}
            >
              <SelectTrigger aria-label="Network card" className="w-48">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {ifs.map((i) => (
                  <SelectItem key={i.name} value={i.name}>
                    {i.name}
                    {i.status && !i.status.supported ? " (can't wake)" : ""}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <ul className="mt-4 flex flex-col divide-y rounded-md border text-[13px]">
            {ifs.map((i) => (
              <li key={i.name} className="flex items-start justify-between gap-3 px-3 py-2">
                <span className="min-w-0">
                  <span className="figures font-semibold">{i.name}</span>
                  <span className="figures block text-xs text-muted-foreground">
                    {i.mac} · {i.subnet}
                    {i.status?.modes ? ` · modes ${i.status.modes}` : ""}
                  </span>
                  {i.status?.reason && !i.status.supported ? (
                    <span className="block text-xs text-muted-foreground">{i.status.reason}</span>
                  ) : null}
                </span>
                {supportBadge(i)}
              </li>
            ))}
          </ul>
          {on && current?.status && !current.status.persisted ? (
            <p className="mt-2 text-xs text-warning">
              Armed now, but the boot-time unit isn't enabled, so a reboot may disarm it. Toggle it off and on
              to retry.
            </p>
          ) : null}
          <p className="mt-3 text-xs text-muted-foreground">
            Also turn on Wake-on-LAN (sometimes called “Power on by PCI-E”) in the BIOS/UEFI. Wi-Fi cards
            usually can't wake a machine.
          </p>
        </>
      )}
    </Panel>
  );
}

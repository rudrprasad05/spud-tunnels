import { useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { Check, ChevronsUpDown } from "lucide-react";
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import { Initials } from "@/components/kana/initials";
import { StatusDot } from "@/components/kana/status";
import { useCurrentDevice } from "@/hooks/use-device";
import { useDevices } from "@/lib/queries";
import { osArch } from "@/lib/format";
import { DEVICE_PAGES, devicePath, setLastDevice } from "@/lib/nav";
import { deviceStatus } from "@/lib/status";
import { activeMaintenance, useMaintenanceMap } from "@/lib/maintenance";
import { maintenanceStatus } from "@/lib/status";
import { cn } from "@/lib/utils";

export function DeviceSwitcher({ onNavigate }: { onNavigate?: () => void }) {
  const [open, setOpen] = useState(false);
  const nav = useNavigate();
  const loc = useLocation();
  const { id, device, status } = useCurrentDevice();
  const devices = useDevices();
  const map = useMaintenanceMap();
  const slug = DEVICE_PAGES.find((p) => loc.pathname.endsWith(`/${p.slug}`))?.slug ?? "dashboard";

  const go = (to: string) => {
    setOpen(false);
    onNavigate?.();
    // The router-level dirty guard asks before discarding unsaved edits.
    nav(to);
  };
  const pick = (deviceId: string) => {
    setLastDevice(deviceId);
    go(devicePath(deviceId, slug));
  };

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label="Switch device"
          className="flex min-h-12 w-full items-center gap-2.5 rounded-lg border bg-card p-2 text-left hover:bg-muted/50"
        >
          <Initials name={device?.name ?? "Fleet"} dark={!id} />
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[13px] font-semibold leading-4">
              {id ? (device?.name ?? "Loading…") : "Fleet overview"}
            </span>
            <span className="block truncate text-[11px] leading-4 text-muted-foreground">
              {id
                ? `${osArch(device?.os, device?.architecture)} · ${status?.label ?? "…"}`
                : `${devices.data?.length ?? 0} devices`}
            </span>
          </span>
          <ChevronsUpDown className="size-4 shrink-0 text-muted-foreground" aria-hidden />
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-[280px] overflow-hidden">
        <Command>
          <CommandInput placeholder="Find a device…" />
          <CommandList>
            <CommandEmpty>No device found.</CommandEmpty>
            <CommandGroup heading="Fleet">
              <CommandItem value="fleet overview" onSelect={() => go("/")}>
                <Initials name="Fleet" dark className="size-7" />
                <span className="flex-1">Fleet overview</span>
                {!id ? <Check aria-label="Current" /> : null}
              </CommandItem>
            </CommandGroup>
            <CommandGroup heading="Devices">
              {(devices.data ?? []).map((d) => {
                const m = activeMaintenance(map, d);
                const st = m ? maintenanceStatus(m.label) : deviceStatus(d);
                return (
                  <CommandItem
                    key={d.id}
                    value={`${d.name} ${d.hostname} ${d.id}`}
                    onSelect={() => pick(d.id)}
                  >
                    <Initials name={d.name} className="size-7" />
                    <span className="min-w-0 flex-1 truncate">{d.name}</span>
                    <span className="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                      <StatusDot status={st} />
                      <span className={cn("max-w-[84px] truncate")}>{st.label}</span>
                    </span>
                    {d.id === id ? <Check aria-label="Current device" /> : null}
                  </CommandItem>
                );
              })}
              {devices.isPending ? (
                <div className="px-2 py-3 text-xs text-muted-foreground">Loading devices…</div>
              ) : null}
            </CommandGroup>
          </CommandList>
          <p className="border-t px-3 py-2 text-[11px] text-muted-foreground">
            Switching keeps you signed in. Data always comes from the selected device.
          </p>
        </Command>
      </PopoverContent>
    </Popover>
  );
}

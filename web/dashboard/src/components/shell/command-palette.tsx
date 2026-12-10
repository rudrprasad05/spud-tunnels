import { useEffect } from "react";
import { useNavigate } from "react-router";
import { toast } from "sonner";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import {
  Command,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
} from "@/components/ui/command";
import { CircleDot, LayoutGrid, RefreshCw } from "lucide-react";
import { useDeviceId } from "@/hooks/use-device";
import { useDevices } from "@/lib/queries";
import { DEVICE_PAGES, FLEET_PAGES, devicePath, setLastDevice } from "@/lib/nav";
import { checkForUpdates } from "@/lib/api";
import { useQueryClient } from "@tanstack/react-query";

export function CommandPalette({
  open,
  onOpenChange,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
}) {
  const nav = useNavigate();
  const id = useDeviceId();
  const devices = useDevices();
  const qc = useQueryClient();

  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        onOpenChange(!open);
      }
    };
    window.addEventListener("keydown", h);
    return () => window.removeEventListener("keydown", h);
  }, [open, onOpenChange]);

  const run = (fn: () => void) => {
    onOpenChange(false);
    fn();
  };
  const checkUpdates = () =>
    run(() => {
      const target = id ?? devices.data?.find((d) => d.isHub)?.id;
      if (!target) return;
      toast.promise(
        checkForUpdates(target).then((r) => {
          void qc.invalidateQueries({ queryKey: ["updates", target] });
          if (!r.ok) throw new Error(r.status.lastError ?? "check failed");
          return r;
        }),
        {
          loading: "Checking for updates…",
          success: (r) =>
            r.status.updateAvailable
              ? `Version ${r.status.latestVersion} is available`
              : "Spudshell is up to date",
          error: (e) => `Update check failed: ${e instanceof Error ? e.message : "unknown error"}`,
        },
      );
    });

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="top-[20%] max-w-lg translate-y-0 gap-0 overflow-hidden p-0">
        <DialogTitle className="sr-only">Command palette</DialogTitle>
        <DialogDescription className="sr-only">Jump to a device or page, or run an action.</DialogDescription>
        <Command>
          <CommandInput placeholder="Jump to a device or page…" />
          <CommandList>
            <CommandEmpty>No results.</CommandEmpty>
            <CommandGroup heading="Devices">
              <CommandItem value="fleet overview" onSelect={() => run(() => nav("/"))}>
                <LayoutGrid /> Fleet overview
              </CommandItem>
              {(devices.data ?? []).map((d) => (
                <CommandItem
                  key={d.id}
                  value={`device ${d.name} ${d.id}`}
                  onSelect={() =>
                    run(() => {
                      setLastDevice(d.id);
                      nav(devicePath(d.id));
                    })
                  }
                >
                  <CircleDot /> {d.name}
                </CommandItem>
              ))}
            </CommandGroup>
            {id ? (
              <CommandGroup heading="This device">
                {DEVICE_PAGES.map((p) => (
                  <CommandItem
                    key={p.slug}
                    value={`page ${p.label}`}
                    onSelect={() => run(() => nav(devicePath(id, p.slug)))}
                  >
                    <p.icon /> {p.label}
                  </CommandItem>
                ))}
              </CommandGroup>
            ) : null}
            <CommandGroup heading="Fleet">
              {FLEET_PAGES.map((p) => (
                <CommandItem key={p.path} value={`fleet ${p.label}`} onSelect={() => run(() => nav(p.path))}>
                  <p.icon /> Fleet · {p.label}
                </CommandItem>
              ))}
            </CommandGroup>
            <CommandGroup heading="Actions">
              <CommandItem value="check for updates" onSelect={checkUpdates}>
                <RefreshCw /> Check for updates
              </CommandItem>
            </CommandGroup>
          </CommandList>
        </Command>
      </DialogContent>
    </Dialog>
  );
}

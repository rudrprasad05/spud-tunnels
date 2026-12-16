import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { powerDevice, type ManagedDevice, type PowerAction } from "@/lib/api";

const COPY: Record<PowerAction, { verb: string; title: string; pending: string; effect: string }> = {
  reboot: {
    verb: "Reboot",
    title: "Reboot",
    pending: "Reboot requested",
    effect: "The device goes offline until it starts again.",
  },
  shutdown: {
    verb: "Shut down",
    title: "Shut down",
    pending: "Shutdown requested",
    effect:
      "The device powers off and stays off. Spudshell can only bring it back with Wake-on-LAN, if it is armed; otherwise someone has to press its power button.",
  },
};

/** Confirms a reboot or shutdown by having the owner retype the device's name. */
export function PowerDialog({
  device,
  action,
  onOpenChange,
}: {
  device: ManagedDevice;
  /** The action to confirm; null keeps the dialog closed. */
  action: PowerAction | null;
  onOpenChange: (o: boolean) => void;
}) {
  const [typed, setTyped] = useState("");
  // Keep the last action while the dialog animates closed.
  const [last, setLast] = useState<PowerAction>("reboot");
  if (action && action !== last) setLast(action);
  const a = action ?? last;
  const copy = COPY[a];
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: () => powerDevice(device.id, a, typed),
    onSuccess: (r) => {
      toast.success(r.message || `${copy.pending} for ${device.name}`);
      void qc.invalidateQueries({ queryKey: ["devices"] });
      void qc.invalidateQueries({ queryKey: ["device", device.id] });
      setTyped("");
      onOpenChange(false);
    },
    onError: (e: Error) => toast.error(`${copy.verb} failed: ${e.message}`),
  });
  const matches = typed === device.name;
  return (
    <AlertDialog
      open={action !== null}
      onOpenChange={(o) => {
        if (!o) setTyped("");
        onOpenChange(o);
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>
            {copy.title} {device.name}?
          </AlertDialogTitle>
          <AlertDialogDescription>
            {device.optins.reboot ? null : (
              <span className="mb-2 block font-bold text-warning">
                Power actions are turned off for this device. Enable them in the device's Settings first.
              </span>
            )}
            {copy.effect} <span className="figures">{device.name}</span> · ID{" "}
            <span className="figures break-all">{device.id}</span>
          </AlertDialogDescription>
        </AlertDialogHeader>
        <form
          className="grid gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (matches && !m.isPending) m.mutate();
          }}
        >
          <Label htmlFor="power-confirm">
            Type <span className="figures">{device.name}</span> to confirm
          </Label>
          <Input
            id="power-confirm"
            autoComplete="off"
            autoFocus
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
          />
          <AlertDialogFooter className="mt-2">
            <AlertDialogCancel type="button">Cancel</AlertDialogCancel>
            <Button
              type="submit"
              variant="destructive"
              disabled={!matches || m.isPending || !device.optins.reboot}
            >
              {m.isPending ? "Sending…" : copy.verb}
            </Button>
          </AlertDialogFooter>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  );
}

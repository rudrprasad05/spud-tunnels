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
import { rebootDevice, type ManagedDevice } from "@/lib/api";

export function RebootDialog({
  device,
  open,
  onOpenChange,
}: {
  device: ManagedDevice;
  open: boolean;
  onOpenChange: (o: boolean) => void;
}) {
  const [typed, setTyped] = useState("");
  const qc = useQueryClient();
  const m = useMutation({
    mutationFn: () => rebootDevice(device.id, typed),
    onSuccess: (r) => {
      toast.success(r.message || `Reboot requested for ${device.name}`);
      void qc.invalidateQueries({ queryKey: ["devices"] });
      void qc.invalidateQueries({ queryKey: ["device", device.id] });
      onOpenChange(false);
    },
    onError: (e: Error) => toast.error(`Reboot failed: ${e.message}`),
  });
  const matches = typed === device.name;
  return (
    <AlertDialog
      open={open}
      onOpenChange={(o) => {
        if (!o) setTyped("");
        onOpenChange(o);
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Reboot {device.name}?</AlertDialogTitle>
          <AlertDialogDescription>
            {device.optins.reboot ? null : (
              <span className="mb-2 block font-bold text-warning">
                Reboot is turned off for this device. Enable it in the device's Settings first.
              </span>
            )}
            The device goes offline until it starts again. <span className="figures">{device.name}</span> · ID{" "}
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
          <Label htmlFor="reboot-confirm">
            Type <span className="figures">{device.name}</span> to confirm
          </Label>
          <Input
            id="reboot-confirm"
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
              {m.isPending ? "Sending…" : "Reboot"}
            </Button>
          </AlertDialogFooter>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  );
}

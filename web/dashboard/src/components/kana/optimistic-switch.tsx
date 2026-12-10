import { useState } from "react";
import { toast } from "sonner";
import { Switch } from "@/components/ui/switch";
import { saveSetting } from "@/lib/api";

/** Toggles save immediately and roll back with a toast if saving fails. */
export function OptimisticSwitch({
  settingKey,
  initial,
  label,
  fail,
}: {
  settingKey: string;
  initial: boolean;
  label: string;
  fail?: boolean;
}) {
  const [on, setOn] = useState(initial);
  const [busy, setBusy] = useState(false);
  return (
    <Switch
      checked={on}
      disabled={busy}
      aria-label={label}
      onCheckedChange={async (next) => {
        const prev = on;
        setOn(next);
        setBusy(true);
        try {
          await saveSetting(settingKey, next, fail);
          toast.success(`${label}: ${next ? "on" : "off"}`);
        } catch (e) {
          setOn(prev);
          toast.error(`Couldn't save "${label}": ${(e as Error).message}. Change reverted.`);
        } finally {
          setBusy(false);
        }
      }}
    />
  );
}

import { useEffect, useState } from "react";
import { toast } from "sonner";
import { Switch } from "@/components/ui/switch";

/** Saves immediately and rolls back with a toast if saving fails. */
export function OptimisticSwitch({
  value,
  label,
  onSave,
  disabled,
}: {
  value: boolean;
  label: string;
  onSave: (next: boolean) => Promise<unknown>;
  disabled?: boolean;
}) {
  const [on, setOn] = useState(value);
  const [busy, setBusy] = useState(false);
  useEffect(() => setOn(value), [value]);
  return (
    <Switch
      checked={on}
      disabled={busy || disabled}
      aria-label={label}
      onCheckedChange={async (next) => {
        const prev = on;
        setOn(next);
        setBusy(true);
        try {
          await onSave(next);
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

import { useState } from "react";
import { Power } from "lucide-react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import * as api from "@/lib/api";

/**
 * Sends a Wake-on-LAN packet for a fleet device or manual target. The hub
 * picks an awake relay on the target's LAN unless `relay` names one.
 */
export function WakeButton({
  target,
  name,
  relay,
  variant = "outline",
  size,
}: {
  target: string;
  name: string;
  relay?: string;
  variant?: "outline" | "default" | "ghost";
  size?: "sm" | "default";
}) {
  const [busy, setBusy] = useState(false);
  const qc = useQueryClient();
  return (
    <Button
      variant={variant}
      size={size}
      disabled={busy}
      onClick={async () => {
        setBusy(true);
        try {
          const r = await api.wake(target, relay);
          toast.success(`Wake packet for ${name} sent by ${r.relay}`, {
            description: "A device usually takes 10–60 seconds to boot and report back.",
          });
          window.setTimeout(() => void qc.invalidateQueries({ queryKey: ["devices"] }), 30_000);
        } catch (e) {
          toast.error((e as Error).message);
        } finally {
          setBusy(false);
        }
      }}
    >
      <Power /> {busy ? "Waking…" : "Wake"}
    </Button>
  );
}

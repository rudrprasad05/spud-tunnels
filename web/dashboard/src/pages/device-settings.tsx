import { toast } from "sonner";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { DevicePage } from "@/components/kana/device-page";
import { useDirty } from "@/components/kana/dirty-guard";
import { DummyZone } from "@/components/kana/dummy";
import { OptimisticSwitch } from "@/components/kana/optimistic-switch";
import { Panel } from "@/components/kana/page";
import { useCurrentDevice } from "@/hooks/use-device";
import { saveSetting } from "@/lib/api";

const schema = z.object({
  displayName: z.string().trim().min(1, "A name is required").max(40, "40 characters at most"),
});
type Form = z.infer<typeof schema>;

const OPT_INS: [string, string, string][] = [
  ["collect-docker", "Docker collection", "Report container state and usage"],
  ["collect-logs", "Log access", "Allow reading agent and system logs"],
  ["collect-services", "Service checks", "Watch systemd units and health checks"],
  ["auto-update", "Automatic updates", "Install agent updates in the update window"],
];

export function DeviceSettingsPage() {
  const { device } = useCurrentDevice();
  const f = useForm<Form>({ resolver: zodResolver(schema), values: { displayName: device?.name ?? "" } });
  useDirty("device-settings", f.formState.isDirty);
  return (
    <DevicePage>
      <DummyZone note="Device settings aren't stored by the agent yet.">
        <Panel title="Display name" description="How this device appears across the fleet">
          <form
            className="flex max-w-md flex-col gap-3"
            onSubmit={f.handleSubmit(async (v) => {
              await saveSetting("display-name", v.displayName);
              toast.success(`Saved "${v.displayName}" (sample data)`);
              f.reset(v);
            })}
          >
            <div className="grid gap-1.5">
              <Label htmlFor="dn">Name</Label>
              <Input id="dn" aria-invalid={!!f.formState.errors.displayName} {...f.register("displayName")} />
              {f.formState.errors.displayName ? (
                <p className="text-xs text-destructive">{f.formState.errors.displayName.message}</p>
              ) : null}
            </div>
            <div className="flex gap-2">
              <Button type="submit" disabled={!f.formState.isDirty || f.formState.isSubmitting}>
                Save
              </Button>
              <Button
                type="button"
                variant="outline"
                disabled={!f.formState.isDirty}
                onClick={() => f.reset()}
              >
                Discard
              </Button>
            </div>
          </form>
        </Panel>
        <Panel title="Collection" description="Each switch saves immediately">
          <ul className="flex flex-col divide-y">
            {OPT_INS.map(([k, label, desc], i) => (
              <li key={k} className="flex min-h-14 items-center justify-between gap-4 py-2">
                <div>
                  <div className="font-semibold">{label}</div>
                  <div className="text-xs text-muted-foreground">{desc}</div>
                </div>
                <OptimisticSwitch settingKey={k} label={label} initial={i < 3} />
              </li>
            ))}
          </ul>
        </Panel>
      </DummyZone>
    </DevicePage>
  );
}

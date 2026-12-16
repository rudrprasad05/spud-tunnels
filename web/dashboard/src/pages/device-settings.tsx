import { useState } from "react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { DevicePage } from "@/components/kana/device-page";
import { useDirty } from "@/components/kana/dirty-guard";
import { QueryBoundary } from "@/components/kana/collection";
import { Panel } from "@/components/kana/page";
import { WoLPanel } from "@/components/kana/wol-panel";
import { useCurrentDevice } from "@/hooks/use-device";
import * as api from "@/lib/api";
import type { CatalogEntry, DeviceSettings } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { useAllowlist, useSettings } from "@/lib/queries";

const schema = z.object({
  displayName: z.string().trim().min(1, "A name is required").max(40, "40 characters at most"),
});
type Form = z.infer<typeof schema>;

const LABEL: Record<string, string> = {
  reboot: "Reboot and shut down from the UI",
  restart: "Restart allowlisted units",
  end_process: "End processes",
  storage_map: "Storage map",
  delete_files: "Delete files",
};

function Source({
  s,
  entry,
  id,
  onChanged,
}: {
  s: DeviceSettings;
  entry: CatalogEntry;
  id: string;
  onChanged: () => void;
}) {
  const on = !!s.optins[entry.key];
  const [pending, setPending] = useState<null | "enable" | "disable">(null);
  const [ack, setAck] = useState(false);
  const run = async (body: { enabled: boolean; data?: "keep" | "delete"; acknowledged?: boolean }) => {
    try {
      await api.setOptin(id, entry.key, body);
      toast.success(`${entry.title}: ${body.enabled ? "on" : "off"}`);
      onChanged();
    } catch (e) {
      toast.error(`Couldn't change ${entry.title}: ${(e as Error).message}`);
    } finally {
      setPending(null);
      setAck(false);
    }
  };
  return (
    <li className="flex min-h-14 items-start justify-between gap-4 py-3">
      <div className="min-w-0">
        <div className="font-semibold">{entry.title}</div>
        <div className="text-xs text-muted-foreground">{entry.description}</div>
        <div className="mt-1 text-xs">
          <span className="font-bold">Privacy:</span> {entry.privacy}{" "}
          <span className="text-muted-foreground">· about {formatBytes(entry.estimatedBytesPerDay)}/day</span>
        </div>
      </div>
      <Switch
        checked={on}
        aria-label={entry.title}
        onCheckedChange={(next) => {
          if (next) {
            if (entry.sensitive) setPending("enable");
            else void run({ enabled: true });
          } else setPending("disable");
        }}
      />
      <AlertDialog open={pending !== null} onOpenChange={(o) => !o && setPending(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {pending === "enable" ? `Turn on ${entry.title}?` : `Turn off ${entry.title}?`}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {pending === "enable"
                ? entry.privacy
                : "Choose what happens to the data already collected from this source."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          {pending === "enable" ? (
            <>
              <label className="flex items-start gap-2 text-[13px]">
                <input
                  type="checkbox"
                  checked={ack}
                  onChange={(e) => setAck(e.target.checked)}
                  className="mt-1"
                />
                I understand what this collects and where it is stored (on this device only).
              </label>
              <AlertDialogFooter>
                <AlertDialogCancel>Cancel</AlertDialogCancel>
                <Button disabled={!ack} onClick={() => void run({ enabled: true, acknowledged: true })}>
                  Turn on
                </Button>
              </AlertDialogFooter>
            </>
          ) : (
            <AlertDialogFooter>
              <AlertDialogCancel>Cancel</AlertDialogCancel>
              <Button variant="outline" onClick={() => void run({ enabled: false, data: "keep" })}>
                Turn off, keep data
              </Button>
              <Button variant="destructive" onClick={() => void run({ enabled: false, data: "delete" })}>
                Turn off, delete data
              </Button>
            </AlertDialogFooter>
          )}
        </AlertDialogContent>
      </AlertDialog>
    </li>
  );
}

function Body({ s, id }: { s: DeviceSettings; id: string }) {
  const qc = useQueryClient();
  const allow = useAllowlist(id);
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ["settings", id] });
    void qc.invalidateQueries({ queryKey: ["device", id] });
    void qc.invalidateQueries({ queryKey: ["devices"] });
  };
  const f = useForm<Form>({ resolver: zodResolver(schema), values: { displayName: s.displayName } });
  useDirty("device-settings", f.formState.isDirty);
  const patch = async (p: api.SettingsPatch, ok: string) => {
    try {
      await api.updateSettings(id, p);
      toast.success(ok);
      refresh();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  const [ret, setRet] = useState(String(s.retentionDays));
  const [quota, setQuota] = useState(String(s.quotaMb));
  const data = s.catalog.filter((c) => !LABEL[c.key]);
  const actions = s.catalog.filter((c) => LABEL[c.key]);
  return (
    <>
      <Panel title="Display name" description="How this device appears across the fleet">
        <form
          className="flex max-w-md flex-col gap-3"
          onSubmit={f.handleSubmit(async (v) => {
            await patch({ displayName: v.displayName }, `Renamed to "${v.displayName}"`);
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
            <Button type="button" variant="outline" disabled={!f.formState.isDirty} onClick={() => f.reset()}>
              Discard
            </Button>
          </div>
        </form>
      </Panel>
      <Panel
        title="Data this device collects"
        description="Everything is off until you turn it on. Each switch saves immediately and shows what it collects."
      >
        <ul className="flex flex-col divide-y">
          {data.map((c) => (
            <Source key={c.key} s={s} entry={c} id={id} onChanged={refresh} />
          ))}
        </ul>
        <p className="mt-3 text-xs text-muted-foreground">
          Estimated storage with the current choices: about {formatBytes(s.estimateBytes)} over{" "}
          {s.retentionDays} days. Measured use is below.
        </p>
      </Panel>
      <Panel title="Actions" description="Off by default. Each needs the privileged helper on this device.">
        <ul className="flex flex-col divide-y">
          {actions.map((c) => (
            <Source key={c.key} s={s} entry={c} id={id} onChanged={refresh} />
          ))}
        </ul>
        <div className="mt-3 text-[13px]">
          <div className="font-semibold">Restart allowlist</div>
          {allow.data ? (
            <>
              <p className="text-xs text-muted-foreground">{allow.data.howToEdit}</p>
              <p className="figures mt-1 text-xs">
                {allow.data.units.length ? allow.data.units.join(", ") : "No units allowed"}
              </p>
              {allow.data.note ? <p className="text-xs text-warning">{allow.data.note}</p> : null}
            </>
          ) : null}
        </div>
      </Panel>
      <WoLPanel id={id} />
      <Panel
        title="Retention and storage"
        description={`Using ${formatBytes(s.usage.databaseBytes)} of ${formatBytes(s.usage.quotaBytes)} (${s.usage.percent.toFixed(0)}%). The oldest data is removed first when the quota is reached; the audit log is never removed.`}
      >
        <div className="grid max-w-md gap-3 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <Label htmlFor="ret">Keep history (days)</Label>
            <Input
              id="ret"
              type="number"
              min={1}
              max={90}
              value={ret}
              onChange={(e) => setRet(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="quota">Storage quota (MB)</Label>
            <Input
              id="quota"
              type="number"
              min={16}
              max={8192}
              value={quota}
              onChange={(e) => setQuota(e.target.value)}
            />
          </div>
        </div>
        <Button
          className="mt-3"
          variant="outline"
          onClick={() =>
            void patch({ retentionDays: Number(ret), quotaMb: Number(quota) }, "Retention saved")
          }
        >
          Save retention
        </Button>
        <div className="mt-4 flex items-center justify-between gap-3 text-[13px]">
          <span>
            <span className="font-semibold">Show process command lines</span>
            <span className="block text-xs text-muted-foreground">
              Off by default. Secrets in command lines are masked before leaving the device.
            </span>
          </span>
          <Switch
            checked={s.commandLines}
            aria-label="Show process command lines"
            onCheckedChange={(v) => void patch({ commandLines: v }, `Command lines ${v ? "on" : "off"}`)}
          />
        </div>
      </Panel>
      <Panel title="Updates" description="Which Spudshell releases this device offers">
        <Select
          value={s.updateChannel}
          onValueChange={(v) => void patch({ updateChannel: v }, `Channel: ${v}`)}
        >
          <SelectTrigger aria-label="Update channel" className="w-48">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="stable">Stable</SelectItem>
            <SelectItem value="prerelease">Pre-release</SelectItem>
          </SelectContent>
        </Select>
        <div className="mt-4 flex items-center justify-between gap-3 text-[13px]">
          <span>
            <span className="font-semibold">Install updates automatically</span>
            <span className="block text-xs text-muted-foreground">
              Signed releases are verified, health-checked and rolled back automatically if they fail.
            </span>
          </span>
          <Switch
            checked={s.autoUpdate}
            aria-label="Install updates automatically"
            onCheckedChange={(v) => void patch({ autoUpdate: v }, `Automatic updates ${v ? "on" : "off"}`)}
          />
        </div>
        <div className="mt-4 flex items-center justify-between gap-3 text-[13px]">
          <span>
            <span className="font-semibold">Wait before installing</span>
            <span className="block text-xs text-muted-foreground">
              Use 0 on one canary device and a longer wait on the rest, so a bad release stops at the canary.
            </span>
          </span>
          <Select
            value={String(s.updateDelayHours)}
            onValueChange={(v) => void patch({ updateDelayHours: Number(v) }, `Update delay: ${v} h`)}
          >
            <SelectTrigger aria-label="Wait before installing" className="w-40">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {[0, 1, 6, 24, 72].map((h) => (
                <SelectItem key={h} value={String(h)}>
                  {h === 0 ? "No wait (canary)" : `${h} hours`}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
      </Panel>
    </>
  );
}

export function DeviceSettingsPage() {
  const { id } = useCurrentDevice();
  const q = useSettings(id);
  return (
    <DevicePage>
      <QueryBoundary query={q} rows={6}>
        {(s) => <Body s={s} id={id!} />}
      </QueryBoundary>
    </DevicePage>
  );
}

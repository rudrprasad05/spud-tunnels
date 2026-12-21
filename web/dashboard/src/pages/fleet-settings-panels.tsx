import { useEffect, useState } from "react";
import { Link } from "react-router";
import { Send } from "lucide-react";
import { toast } from "sonner";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { Input, Label } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { LoadingRows, Panel } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import * as api from "@/lib/api";
import type { AlertEmailInfo, AlertEmailPatch, PhoneClient } from "@/lib/api";
import { fromUnix, versionLabel } from "@/lib/format";
import { devicePath } from "@/lib/nav";
import { useDevices } from "@/lib/queries";
import type { Tone } from "@/lib/status";

const deliveryTone: Record<string, Tone> = {
  ok: "success",
  failing: "destructive",
  capped: "warning",
  disabled: "muted",
  "not-configured": "muted",
};
const deliveryLabel: Record<string, string> = {
  ok: "Working",
  failing: "Failing",
  capped: "Daily cap reached",
  disabled: "Off",
  "not-configured": "Not set up",
};

export function AlertEmailPanel() {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["alert-email"], queryFn: api.getAlertEmail });
  const [from, setFrom] = useState("");
  const [to, setTo] = useState("");
  const [key, setKey] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!q.data) return;
    setFrom(q.data.config.from);
    setTo(q.data.config.to.join(", "));
  }, [q.data]);

  const save = async (p: AlertEmailPatch, ok: string) => {
    setBusy(true);
    try {
      const r = await api.putAlertEmail(p);
      qc.setQueryData<AlertEmailInfo>(["alert-email"], r);
      setKey("");
      toast.success(ok);
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setBusy(false);
    }
  };
  const test = async () => {
    setBusy(true);
    try {
      const r = await api.testAlertEmail();
      qc.setQueryData<AlertEmailInfo>(["alert-email"], r);
      toast.success("Test email sent");
    } catch (e) {
      toast.error((e as Error).message);
      void qc.invalidateQueries({ queryKey: ["alert-email"] });
    } finally {
      setBusy(false);
    }
  };

  if (!q.data) return <LoadingRows rows={4} />;
  const { config: c, delivery: d } = q.data;
  const recipients = to
    .split(",")
    .map((x) => x.trim())
    .filter(Boolean);
  return (
    <Panel
      title="Email"
      description="Alerts are emailed through Resend. The settings are shared by every device; each device emails its own alerts, and one online device reports devices that go offline."
    >
      <div className="flex flex-wrap items-center justify-between gap-3 text-[13px]">
        <span className="flex items-center gap-2">
          <span className="font-semibold">Delivery</span>
          <ToneBadge tone={deliveryTone[d.state] ?? "muted"}>{deliveryLabel[d.state] ?? d.state}</ToneBadge>
        </span>
        <span className="flex items-center gap-2">
          <span>Email alerts</span>
          <Switch
            checked={c.enabled}
            disabled={busy}
            aria-label="Email alerts"
            onCheckedChange={(v) => void save({ enabled: v }, `Email alerts ${v ? "on" : "off"}`)}
          />
        </span>
      </div>
      <p className="mt-2 text-xs text-muted-foreground">
        {d.note}
        {d.lastSentAt ? (
          <>
            {" "}
            Last sent <RelTime value={fromUnix(d.lastSentAt)} />. {d.sentToday} sent today from this device.
          </>
        ) : null}
      </p>
      <form
        className="mt-4 grid max-w-xl gap-3"
        onSubmit={(e) => {
          e.preventDefault();
          void save({ from, to: recipients, ...(key ? { apiKey: key } : {}) }, "Email settings saved");
        }}
      >
        <div className="grid gap-1.5">
          <Label htmlFor="ae-key">Resend API key</Label>
          <Input
            id="ae-key"
            type="password"
            autoComplete="off"
            placeholder={c.hasKey ? `Saved (${c.keyHint ?? "hidden"}). Type to replace.` : "re_…"}
            value={key}
            onChange={(e) => setKey(e.target.value)}
          />
          <span className="text-xs text-muted-foreground">
            Use a send-only key. It is encrypted on every device and never shown again.
          </span>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="ae-from">Sender</Label>
          <Input
            id="ae-from"
            placeholder="Spudshell <alerts@your-domain.com>"
            value={from}
            onChange={(e) => setFrom(e.target.value)}
          />
          <span className="text-xs text-muted-foreground">Must be on a domain verified in Resend.</span>
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="ae-to">Recipients</Label>
          <Input
            id="ae-to"
            placeholder="you@example.com"
            value={to}
            onChange={(e) => setTo(e.target.value)}
          />
          <span className="text-xs text-muted-foreground">Up to 5 addresses, separated by commas.</span>
        </div>
        <div className="flex flex-wrap items-end gap-3">
          <div className="grid gap-1.5">
            <Label>Minimum severity</Label>
            <Select
              value={c.minSeverity}
              onValueChange={(v) => void save({ minSeverity: v }, `Minimum severity: ${v}`)}
            >
              <SelectTrigger aria-label="Minimum severity" className="w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="warning">Warning</SelectItem>
                <SelectItem value="critical">Critical only</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1.5">
            <Label>Daily cap per device</Label>
            <Select
              value={String(c.dailyCap)}
              onValueChange={(v) => void save({ dailyCap: Number(v) }, `Daily cap: ${v}`)}
            >
              <SelectTrigger aria-label="Daily cap" className="w-32">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {[10, 25, 50, 100, 250].map((n) => (
                  <SelectItem key={n} value={String(n)}>
                    {n}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
        <div className="flex flex-wrap gap-3">
          <Button type="submit" disabled={busy}>
            Save
          </Button>
          <Button type="button" variant="outline" disabled={busy || !c.hasKey} onClick={() => void test()}>
            <Send /> Send test alert
          </Button>
          {c.hasKey ? (
            <Button
              type="button"
              variant="ghost"
              disabled={busy}
              onClick={() => void save({ clearKey: true }, "API key removed")}
            >
              Remove key
            </Button>
          ) : null}
        </div>
      </form>
    </Panel>
  );
}

export function UpdatePolicyPanel() {
  const devices = useDevices();
  const list = devices.data ?? [];
  const versions = new Set(list.map((d) => d.agentVersion));
  return (
    <Panel
      title="Rollout"
      description="Every device checks for signed releases every hour and installs them automatically. Each device's wait before installing is set in its Settings: use no wait on one canary device and a longer wait on the rest, so a broken release stops at the canary and rolls back there."
    >
      {devices.isLoading ? (
        <LoadingRows rows={3} />
      ) : (
        <>
          <p className="text-[13px]">
            {versions.size <= 1
              ? `All devices run ${versionLabel(list[0]?.agentVersion ?? "")}.`
              : `Devices run ${versions.size} different versions.`}
          </p>
          <ul className="mt-3 divide-y divide-border text-[13px]">
            {list.map((d) => (
              <li key={d.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
                <Link className="font-semibold hover:underline" to={devicePath(d.id, "updates")}>
                  {d.name}
                </Link>
                <span className="font-mono text-muted-foreground">{versionLabel(d.agentVersion)}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </Panel>
  );
}

export function PhonesPanel() {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["phones"], queryFn: api.listPhones });
  const [remove, setRemove] = useState<PhoneClient | null>(null);
  const confirmRemove = async () => {
    if (!remove) return;
    try {
      await api.removePhone(remove.id);
      toast.success(`${remove.name} removed`);
      void qc.invalidateQueries({ queryKey: ["phones"] });
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      setRemove(null);
    }
  };
  return (
    <Panel
      title="Phones"
      description="Phones paired with the Spudshell app. A phone stays signed in for 90 days, then asks for your password and code again. It holds no fleet secrets: removing it here signs it out on every device. Pair a phone with a code from Add device."
    >
      {q.isLoading ? (
        <LoadingRows rows={2} />
      ) : q.isError ? (
        <p className="text-[13px] text-destructive">{q.error.message}</p>
      ) : !q.data?.length ? (
        <p className="text-[13px] text-muted-foreground">No phones paired.</p>
      ) : (
        <ul className="divide-y divide-border text-[13px]">
          {q.data.map((p) => (
            <li key={p.id} className="flex flex-wrap items-center justify-between gap-2 py-2">
              <span className="flex flex-col">
                <span className="font-semibold">{p.name}</span>
                <span className="text-muted-foreground">
                  Paired <RelTime value={fromUnix(p.pairedAt)} />
                  {p.lastSeenHere ? (
                    <>
                      {" "}
                      · last used here <RelTime value={fromUnix(p.lastSeenHere)} />
                    </>
                  ) : null}
                </span>
              </span>
              <span className="flex items-center gap-2">
                {p.expired ? (
                  <ToneBadge tone="warning">Sign-in expired</ToneBadge>
                ) : (
                  <span className="text-muted-foreground">
                    Signed in until <RelTime value={fromUnix(p.expiresAt)} />
                  </span>
                )}
                <Button variant="outline" size="sm" onClick={() => setRemove(p)}>
                  Remove
                </Button>
              </span>
            </li>
          ))}
        </ul>
      )}
      <AlertDialog open={!!remove} onOpenChange={(o) => !o && setRemove(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Remove {remove?.name}?</AlertDialogTitle>
            <AlertDialogDescription>
              The phone is signed out on every device. To use it again, pair it with a new code.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void confirmRemove()}>Remove</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </Panel>
  );
}

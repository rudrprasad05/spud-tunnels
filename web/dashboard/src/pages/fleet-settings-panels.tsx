import { useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import { Download, Send } from "lucide-react";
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
import type { AlertEmailInfo, AlertEmailPatch, ManagedDevice, PhoneClient } from "@/lib/api";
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

type UpdateRow = { tone: Tone; text: string; done: boolean };

/** Version strings compare without a leading "v" (tags and builds differ). */
const sameVersion = (a?: string, b?: string) => !!a && !!b && a.replace(/^v/, "") === b.replace(/^v/, "");

/** How long to follow installs before giving up on a device that went quiet. */
const FOLLOW_MS = 10 * 60_000;

/**
 * Starts the update on every online device. Each device still runs its own
 * update: the helper verifies the release, health-checks the restarted agent
 * and rolls back on failure. Nothing is forced, so a version a device already
 * rolled back stays skipped there. The device serving this dashboard goes last,
 * because it restarts and would drop the requests to the others.
 */
function useUpdateAll() {
  const [rows, setRows] = useState<Record<string, UpdateRow>>({});
  const [running, setRunning] = useState(false);
  const alive = useRef(true);
  useEffect(() => () => void (alive.current = false), []);
  const set = (id: string, r: UpdateRow) => alive.current && setRows((prev) => ({ ...prev, [id]: r }));

  const start = async (devices: ManagedDevice[]) => {
    setRunning(true);
    setRows({});
    const online = devices.filter((d) => d.reachability === "online");
    for (const d of devices) {
      if (d.reachability !== "online") set(d.id, { tone: "muted", text: "Skipped: not online", done: true });
    }
    // The version each started install should reach: an old "installed" or
    // "rolled_back" state from an earlier update must not count.
    const target: Record<string, string> = {};
    const startOne = async (d: ManagedDevice): Promise<boolean> => {
      set(d.id, { tone: "muted", text: "Checking…", done: false });
      try {
        const r = await api.checkForUpdates(d.id);
        const st = r.status;
        if (!r.ok) {
          set(d.id, {
            tone: "destructive",
            text: `Check failed: ${st.lastError ?? "unknown error"}`,
            done: true,
          });
          return false;
        }
        if (!st.updateAvailable) {
          set(d.id, {
            tone: "success",
            text: `Up to date (${versionLabel(st.installedVersion)})`,
            done: true,
          });
          return false;
        }
        if (st.latestVersion && st.install?.badVersions.includes(st.latestVersion)) {
          set(d.id, {
            tone: "warning",
            text: `Skipped: ${versionLabel(st.latestVersion)} failed here before. Install it from the device's Updates page to retry.`,
            done: true,
          });
          return false;
        }
        if (!st.installAvailable) {
          set(d.id, { tone: "warning", text: st.installNote || "Can't install from the UI", done: true });
          return false;
        }
        await api.installUpdate(d.id, false);
        target[d.id] = st.latestVersion ?? "";
        set(d.id, {
          tone: "muted",
          text: `Installing ${versionLabel(st.latestVersion ?? "")}…`,
          done: false,
        });
        return true;
      } catch (e) {
        set(d.id, { tone: "destructive", text: (e as Error).message, done: true });
        return false;
      }
    };
    const others = online.filter((d) => !d.isHub);
    const hub = online.filter((d) => d.isHub);
    const started = (await Promise.all(others.map(async (d) => ((await startOne(d)) ? d : null)))).filter(
      (d): d is ManagedDevice => d !== null,
    );
    for (const d of hub) if (await startOne(d)) started.push(d);

    // Follow each install to its outcome. Devices restart during it, so
    // failed requests mean "restarting", not "failed".
    const pending = new Set(started.map((d) => d.id));
    const deadline = Date.now() + FOLLOW_MS;
    while (pending.size && Date.now() < deadline && alive.current) {
      await new Promise((r) => setTimeout(r, 5000));
      await Promise.all(
        [...pending].map(async (id) => {
          try {
            const st = await api.getUpdates(id);
            const s = st.install?.state;
            const mine = sameVersion(st.install?.version, target[id]);
            if (sameVersion(st.installedVersion, target[id])) {
              set(id, {
                tone: "success",
                text: `Installed ${versionLabel(st.installedVersion)}`,
                done: true,
              });
              pending.delete(id);
            } else if (mine && s === "rolled_back") {
              set(id, {
                tone: "warning",
                text: `Rolled back to ${versionLabel(st.installedVersion)}${st.install?.error ? `: ${st.install.error}` : ""}`,
                done: true,
              });
              pending.delete(id);
            } else if (mine && s === "failed") {
              set(id, {
                tone: "destructive",
                text: `Failed: ${st.install?.error ?? "unknown error"}`,
                done: true,
              });
              pending.delete(id);
            } else if (s === "running") {
              set(id, {
                tone: "muted",
                text: `Installing${st.install?.phase ? `: ${st.install.phase}` : "…"}`,
                done: false,
              });
            }
          } catch {
            set(id, { tone: "muted", text: "Restarting…", done: false });
          }
        }),
      );
    }
    for (const id of pending) {
      set(id, { tone: "warning", text: "No result yet. Check the device's Updates page.", done: true });
    }
    if (alive.current) setRunning(false);
  };
  return { rows, running, start };
}

export function UpdatePolicyPanel() {
  const devices = useDevices();
  const qc = useQueryClient();
  const list = devices.data ?? [];
  const versions = new Set(list.map((d) => d.agentVersion));
  const updateAll = useUpdateAll();
  const [confirmAll, setConfirmAll] = useState(false);
  const wasRunning = useRef(false);
  useEffect(() => {
    if (wasRunning.current && !updateAll.running) void qc.invalidateQueries({ queryKey: ["devices"] });
    wasRunning.current = updateAll.running;
  }, [updateAll.running, qc]);
  return (
    <Panel
      actions={
        <Button disabled={updateAll.running || !list.length} onClick={() => setConfirmAll(true)}>
          <Download /> {updateAll.running ? "Updating…" : "Update all devices"}
        </Button>
      }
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
                <span className="flex items-center gap-2">
                  {updateAll.rows[d.id] ? (
                    <ToneBadge tone={updateAll.rows[d.id].tone}>{updateAll.rows[d.id].text}</ToneBadge>
                  ) : null}
                  <span className="font-mono text-muted-foreground">{versionLabel(d.agentVersion)}</span>
                </span>
              </li>
            ))}
          </ul>
        </>
      )}
      <AlertDialog open={confirmAll} onOpenChange={setConfirmAll}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Update all devices now?</AlertDialogTitle>
            <AlertDialogDescription>
              Every online device checks for the latest release and installs it now, ignoring its wait time.
              Each device verifies the release, restarts Spudshell, checks it and rolls back on its own if it
              fails. A version that already failed on a device is skipped there. This device goes last, so the
              dashboard briefly reconnects.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void updateAll.start(list)}>Update all</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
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

import { useState } from "react";
import { Link } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { MoreHorizontal, Plus } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { DeviceAvatar } from "@/components/kana/device-avatar";
import { EmptyState, ErrorBanner, LoadingRows, Page, PageHeader, Panel } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { WakeButton } from "@/components/kana/wake-button";
import * as api from "@/lib/api";
import type { WakeRelay, WakeTargetEntry } from "@/lib/api";
import { devicePath } from "@/lib/nav";

const AUTO = "__auto";

const reachTone = { online: "success", stale: "warning", unreachable: "warning", offline: "muted" } as const;

function RelayPicker({
  t,
  awake,
  value,
  onChange,
}: {
  t: WakeTargetEntry;
  awake: WakeRelay[];
  value: string;
  onChange: (v: string) => void;
}) {
  const onLan = new Set(t.relays.map((r) => r.id));
  const others = awake.filter((a) => !onLan.has(a.id) && a.id !== t.id);
  return (
    <Select value={value} onValueChange={onChange}>
      <SelectTrigger aria-label={`Device that sends the wake for ${t.name}`} className="w-52">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value={AUTO}>
          {t.relays.length ? `Auto (${t.relays[0].name})` : "Auto (no device on its LAN)"}
        </SelectItem>
        {t.relays.map((r) => (
          <SelectItem key={r.id} value={r.id}>
            {r.name}
          </SelectItem>
        ))}
        {others.map((r) => (
          <SelectItem key={r.id} value={r.id}>
            {r.name} (not on its LAN)
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function TargetRow({
  t,
  awake,
  onEdit,
  onDelete,
}: {
  t: WakeTargetEntry;
  awake: WakeRelay[];
  onEdit?: () => void;
  onDelete?: () => void;
}) {
  const [relay, setRelay] = useState(AUTO);
  const canWake = t.enabled && (t.relays.length > 0 || relay !== AUTO);
  return (
    <li className="flex flex-wrap items-center gap-3 py-3">
      <DeviceAvatar name={t.name} icon={t.icon} />
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          {t.kind === "device" ? (
            <Link className="truncate font-semibold hover:underline" to={devicePath(t.id)}>
              {t.name}
            </Link>
          ) : (
            <span className="truncate font-semibold">{t.name}</span>
          )}
          {t.reachability ? (
            <ToneBadge tone={reachTone[t.reachability]}>
              {t.reachability === "online" ? "Awake" : t.reachability}
            </ToneBadge>
          ) : null}
        </div>
        <div className="figures text-xs text-muted-foreground">
          {t.enabled ? (
            <>
              {t.mac}
              {t.subnet ? ` · ${t.subnet}` : " · subnet unknown: sent on every LAN of the chosen device"}
            </>
          ) : (
            <>
              {t.reason}{" "}
              {t.kind === "device" ? (
                <Link className="underline" to={devicePath(t.id, "settings")}>
                  Open settings
                </Link>
              ) : null}
            </>
          )}
        </div>
      </div>
      {t.enabled ? (
        <>
          <RelayPicker t={t} awake={awake} value={relay} onChange={setRelay} />
          {canWake ? (
            <WakeButton target={t.id} name={t.name} relay={relay === AUTO ? undefined : relay} size="sm" />
          ) : (
            <Button size="sm" variant="outline" disabled title="No awake fleet device is on its LAN">
              Wake
            </Button>
          )}
        </>
      ) : null}
      {onEdit ? (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon" aria-label={`${t.name} actions`}>
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent>
            <DropdownMenuItem onSelect={onEdit}>Edit</DropdownMenuItem>
            <DropdownMenuItem data-variant="destructive" onSelect={onDelete}>
              Remove
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      ) : null}
    </li>
  );
}

function TargetDialog({
  open,
  target,
  onClose,
}: {
  open: boolean;
  target: WakeTargetEntry | null;
  onClose: () => void;
}) {
  const qc = useQueryClient();
  const [form, setForm] = useState({ name: "", mac: "", subnet: "" });
  const [key, setKey] = useState<string | null>(null);
  const k = open ? (target?.id ?? "new") : null;
  if (k !== key) {
    setKey(k);
    setForm({ name: target?.name ?? "", mac: target?.mac ?? "", subnet: target?.subnet ?? "" });
  }
  const set = (f: keyof typeof form) => (e: React.ChangeEvent<HTMLInputElement>) =>
    setForm({ ...form, [f]: e.target.value });
  return (
    <Dialog open={open} onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogTitle>{target ? `Edit ${target.name}` : "Add a machine to wake"}</DialogTitle>
        <DialogDescription>
          For a machine that doesn't run Spudshell, such as a NAS or desktop. It is shared with every device
          in the fleet.
        </DialogDescription>
        <form
          className="flex flex-col gap-3"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              const body = { name: form.name, mac: form.mac, subnet: form.subnet };
              if (target) await api.updateWakeTarget(target.id, body);
              else await api.createWakeTarget(body);
              toast.success(target ? "Saved" : "Added");
              void qc.invalidateQueries({ queryKey: ["wol-fleet"] });
              onClose();
            } catch (x) {
              toast.error((x as Error).message);
            }
          }}
        >
          <Label htmlFor="wt-name">Name</Label>
          <Input id="wt-name" value={form.name} onChange={set("name")} maxLength={64} autoFocus />
          <Label htmlFor="wt-mac">MAC address</Label>
          <Input
            id="wt-mac"
            className="figures"
            value={form.mac}
            onChange={set("mac")}
            placeholder="aa:bb:cc:dd:ee:ff"
            autoComplete="off"
          />
          <Label htmlFor="wt-subnet">Subnet (optional)</Label>
          <Input
            id="wt-subnet"
            className="figures"
            value={form.subnet}
            onChange={set("subnet")}
            placeholder="192.168.1.0/24"
            autoComplete="off"
          />
          <p className="text-xs text-muted-foreground">
            With a subnet, Spudshell picks an awake device on that LAN to send the packet. Without one, you
            choose the device and it broadcasts on every LAN it is on.
          </p>
          <Button type="submit" disabled={!form.name.trim() || !form.mac.trim()}>
            {target ? "Save" : "Add"}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export function FleetWakePage() {
  const q = useQuery({ queryKey: ["wol-fleet"], queryFn: api.getWoL, refetchInterval: 15_000 });
  const qc = useQueryClient();
  const [editing, setEditing] = useState<WakeTargetEntry | null>(null);
  const [adding, setAdding] = useState(false);
  const targets = q.data?.targets ?? [];
  const devices = targets.filter((t) => t.kind === "device" && t.id !== q.data?.hubId);
  const manual = targets.filter((t) => t.kind === "manual");
  const awake = q.data?.awake ?? [];
  return (
    <Page>
      <PageHeader
        eyebrow="Fleet"
        title="Wake-on-LAN"
        description="Power on sleeping machines. A magic packet only travels within a LAN, so an awake fleet device on the target's network sends it for you."
        actions={
          <Button onClick={() => setAdding(true)}>
            <Plus /> Add machine
          </Button>
        }
      />
      {q.isError ? (
        <ErrorBanner
          title="Can't load Wake-on-LAN"
          message={q.error.message}
          onRetry={() => void q.refetch()}
        />
      ) : null}
      <Panel
        title="Fleet devices"
        description="Turn Wake-on-LAN on in each device's settings while it is awake; it publishes the network card to wake."
      >
        {q.isPending ? (
          <LoadingRows />
        ) : devices.length === 0 ? (
          <EmptyState title="No other devices" description="Pair another device to wake it from here." />
        ) : (
          <ul className="flex flex-col divide-y">
            {devices.map((t) => (
              <TargetRow key={t.id} t={t} awake={awake} />
            ))}
          </ul>
        )}
      </Panel>
      <Panel title="Other machines" description="Machines without Spudshell, woken by MAC address.">
        {q.isPending ? (
          <LoadingRows />
        ) : manual.length === 0 ? (
          <EmptyState
            title="None yet"
            description="Add a NAS, desktop or other machine by its MAC address."
            action={
              <Button variant="outline" onClick={() => setAdding(true)}>
                <Plus /> Add machine
              </Button>
            }
          />
        ) : (
          <ul className="flex flex-col divide-y">
            {manual.map((t) => (
              <TargetRow
                key={t.id}
                t={t}
                awake={awake}
                onEdit={() => setEditing(t)}
                onDelete={async () => {
                  try {
                    await api.deleteWakeTarget(t.id);
                    toast.success(`${t.name} removed`);
                    void qc.invalidateQueries({ queryKey: ["wol-fleet"] });
                  } catch (e) {
                    toast.error((e as Error).message);
                  }
                }}
              />
            ))}
          </ul>
        )}
      </Panel>
      <TargetDialog
        open={adding || !!editing}
        target={editing}
        onClose={() => {
          setAdding(false);
          setEditing(null);
        }}
      />
    </Page>
  );
}

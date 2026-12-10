import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { Pencil, Play, Plus, RotateCw, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { DataTable } from "@/components/kana/data-table";
import { DevicePage } from "@/components/kana/device-page";
import { CollectionGate, QueryBoundary } from "@/components/kana/collection";
import { EmptyState, Panel } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { useCurrentDevice } from "@/hooks/use-device";
import * as api from "@/lib/api";
import type { Check, CheckInput, CheckResult, Unit } from "@/lib/api";
import { fromUnix } from "@/lib/format";
import { useServices } from "@/lib/queries";
import { stateTone } from "@/lib/status";

const BLANK: CheckInput = {
  name: "",
  type: "http",
  target: "",
  intervalSeconds: 60,
  timeoutSeconds: 5,
  expect: "",
  warnDays: 14,
  failDays: 3,
};

function CheckSheet({
  check,
  open,
  onOpenChange,
  onSave,
}: {
  check: Check | null;
  open: boolean;
  onOpenChange: (o: boolean) => void;
  onSave: (c: CheckInput) => Promise<void>;
}) {
  const [v, setV] = useState<CheckInput>(check ?? BLANK);
  const [err, setErr] = useState("");
  const [key, setKey] = useState<string | null>(null);
  const cur = check?.id ?? "new";
  if (open && key !== cur) {
    setKey(cur);
    setV(check ?? BLANK);
    setErr("");
  }
  if (!open && key !== null) setKey(null);
  const set = <K extends keyof CheckInput>(k: K, val: CheckInput[K]) => setV((x) => ({ ...x, [k]: val }));
  const hint =
    v.type === "http"
      ? "https://example.test/health"
      : v.type === "tcp"
        ? "192.0.2.10:5432"
        : "example.test:443";
  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent>
        <form
          className="flex min-h-0 flex-1 flex-col gap-4"
          onSubmit={async (e) => {
            e.preventDefault();
            try {
              await onSave(v);
              onOpenChange(false);
            } catch (x) {
              setErr((x as Error).message);
            }
          }}
        >
          <SheetHeader>
            <SheetTitle>{check ? "Edit check" : "Add check"}</SheetTitle>
            <SheetDescription>
              Checks run from this device. Targets are validated by the agent.
            </SheetDescription>
          </SheetHeader>
          <div className="flex flex-col gap-4 px-5">
            <div className="grid gap-1.5">
              <Label htmlFor="c-name">Name</Label>
              <Input
                id="c-name"
                value={v.name}
                onChange={(e) => set("name", e.target.value)}
                required
                maxLength={60}
              />
            </div>
            <div className="grid gap-1.5">
              <Label>Type</Label>
              <Select value={v.type} onValueChange={(t) => set("type", t as Check["type"])}>
                <SelectTrigger aria-label="Check type">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="http">HTTP(S) request</SelectItem>
                  <SelectItem value="tcp">TCP connect</SelectItem>
                  <SelectItem value="tls">TLS certificate expiry</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="c-target">Target</Label>
              <Input
                id="c-target"
                value={v.target}
                placeholder={hint}
                onChange={(e) => set("target", e.target.value)}
                required
              />
            </div>
            {v.type === "http" ? (
              <div className="grid gap-1.5">
                <Label htmlFor="c-exp">Expected status (optional)</Label>
                <Input
                  id="c-exp"
                  value={v.expect ?? ""}
                  placeholder="200"
                  onChange={(e) => set("expect", e.target.value)}
                />
              </div>
            ) : null}
            {v.type === "tls" ? (
              <div className="grid grid-cols-2 gap-3">
                <div className="grid gap-1.5">
                  <Label htmlFor="c-w">Warn at (days left)</Label>
                  <Input
                    id="c-w"
                    type="number"
                    value={v.warnDays}
                    onChange={(e) => set("warnDays", Number(e.target.value))}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label htmlFor="c-f">Fail at (days left)</Label>
                  <Input
                    id="c-f"
                    type="number"
                    value={v.failDays}
                    onChange={(e) => set("failDays", Number(e.target.value))}
                  />
                </div>
              </div>
            ) : null}
            <div className="grid grid-cols-2 gap-3">
              <div className="grid gap-1.5">
                <Label htmlFor="c-i">Every (seconds)</Label>
                <Input
                  id="c-i"
                  type="number"
                  value={v.intervalSeconds}
                  onChange={(e) => set("intervalSeconds", Number(e.target.value))}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="c-t">Timeout (seconds)</Label>
                <Input
                  id="c-t"
                  type="number"
                  value={v.timeoutSeconds}
                  onChange={(e) => set("timeoutSeconds", Number(e.target.value))}
                />
              </div>
            </div>
            {err ? (
              <p role="alert" className="text-xs text-destructive">
                {err}
              </p>
            ) : null}
          </div>
          <SheetFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit">Save</Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  );
}

function RestartDialog({
  unit,
  deviceId,
  deviceName,
  onClose,
}: {
  unit: string | null;
  deviceId: string;
  deviceName: string;
  onClose: () => void;
}) {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  return (
    <AlertDialog
      open={!!unit}
      onOpenChange={(o) => {
        if (!o) {
          setTyped("");
          onClose();
        }
      }}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Restart {unit}?</AlertDialogTitle>
          <AlertDialogDescription>
            This restarts the unit on {deviceName}. It is on the device's restart allowlist and the action is
            recorded in the audit log.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <Label htmlFor="rs">
          Type <span className="figures">{unit}</span> to confirm
        </Label>
        <Input id="rs" autoComplete="off" value={typed} onChange={(e) => setTyped(e.target.value)} />
        <AlertDialogFooter>
          <AlertDialogCancel>Cancel</AlertDialogCancel>
          <Button
            variant="destructive"
            disabled={typed !== unit || busy}
            onClick={async () => {
              setBusy(true);
              try {
                const r = await api.restartUnit(deviceId, unit!);
                toast.success(
                  r.dryRun
                    ? `${unit}: helper is in dry-run mode, nothing was restarted`
                    : `Restart requested for ${unit}`,
                );
                setTyped("");
                onClose();
              } catch (e) {
                toast.error((e as Error).message);
              } finally {
                setBusy(false);
              }
            }}
          >
            {busy ? "Sending…" : "Restart"}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}

export function DeviceServicesPage() {
  const { id, device } = useCurrentDevice();
  const q = useServices(id);
  const qc = useQueryClient();
  const [edit, setEdit] = useState<Check | null>(null);
  const [open, setOpen] = useState(false);
  const [restart, setRestart] = useState<string | null>(null);
  const [watchText, setWatchText] = useState<string | null>(null);
  const refresh = () => void qc.invalidateQueries({ queryKey: ["services", id] });
  const columns = useMemo(
    () =>
      [
        {
          id: "name",
          accessorFn: (u) => u.name,
          header: "Unit",
          cell: ({ row }) => (
            <span className="font-semibold">
              {row.original.name}
              {row.original.watched ? (
                <span className="ml-2 text-[11px] text-muted-foreground">watched</span>
              ) : null}
            </span>
          ),
        },
        {
          id: "state",
          accessorFn: (u) => u.active,
          header: "State",
          cell: ({ row }) => (
            <ToneBadge tone={row.original.failed ? "destructive" : stateTone(row.original.active)}>
              {row.original.active}/{row.original.sub}
            </ToneBadge>
          ),
        },
        {
          id: "desc",
          accessorFn: (u) => u.description ?? "",
          header: "Description",
          cell: ({ getValue }) => <span className="text-muted-foreground">{getValue() as string}</span>,
        },
        {
          id: "restarts",
          accessorFn: (u) => u.restarts ?? 0,
          header: "Restarts",
          cell: ({ getValue }) => <span className="figures">{getValue() as number}</span>,
        },
      ] as ColumnDef<Unit, unknown>[],
    [],
  );
  return (
    <DevicePage
      wide
      actions={
        <Button
          variant="outline"
          onClick={() => {
            setEdit(null);
            setOpen(true);
          }}
        >
          <Plus /> Add check
        </Button>
      }
    >
      <QueryBoundary query={q}>
        {(r) => (
          <>
            <Panel title="Health checks" description="HTTP, TCP and TLS-expiry checks run from this device">
              <CollectionGate
                deviceId={id ?? ""}
                collection={r.checksCollection}
                title="Checks"
                optIn="Services and checks"
                hasData={r.checks.length > 0}
              >
                {r.checks.length === 0 ? (
                  <EmptyState
                    title="No checks yet"
                    description="Add one to watch an address or certificate."
                  />
                ) : (
                  <ul className="flex flex-col divide-y">
                    {r.checks.map(({ check: c, result }) => (
                      <li key={c.id} className="flex flex-wrap items-center gap-2 py-2.5">
                        <div className="min-w-0 flex-1">
                          <div className="font-semibold">
                            {c.name}{" "}
                            <span className="text-xs font-normal text-muted-foreground">
                              {c.type.toUpperCase()}
                            </span>
                          </div>
                          <div className="figures truncate text-xs text-muted-foreground">{c.target}</div>
                          {result ? (
                            <div className="text-xs text-muted-foreground">
                              {result.detail} · {result.latencyMs} ms ·{" "}
                              <RelTime value={fromUnix(result.time)} />
                            </div>
                          ) : (
                            <div className="text-xs text-muted-foreground">Not run yet</div>
                          )}
                        </div>
                        {result ? <ToneBadge tone={stateTone(result.state)}>{result.state}</ToneBadge> : null}
                        <Button
                          variant="ghost"
                          size="icon"
                          aria-label={`Run ${c.name} now`}
                          onClick={async () => {
                            try {
                              const x: CheckResult = await api.runCheck(id!, c.id);
                              toast.success(`${c.name}: ${x.state}`);
                              refresh();
                            } catch (e) {
                              toast.error((e as Error).message);
                            }
                          }}
                        >
                          <Play />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          aria-label={`Edit ${c.name}`}
                          onClick={() => {
                            setEdit(c);
                            setOpen(true);
                          }}
                        >
                          <Pencil />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          aria-label={`Delete ${c.name}`}
                          onClick={async () => {
                            try {
                              await api.deleteCheck(id!, c.id);
                              toast.success(`Deleted ${c.name}`);
                              refresh();
                            } catch (e) {
                              toast.error((e as Error).message);
                            }
                          }}
                        >
                          <Trash2 />
                        </Button>
                      </li>
                    ))}
                  </ul>
                )}
              </CollectionGate>
            </Panel>
            <Panel
              title="systemd units"
              description="Failed units and the units you watch. Restart is offered only for units on the device's allowlist."
            >
              <CollectionGate
                deviceId={id ?? ""}
                collection={r.collection}
                title="Services"
                optIn="Services and checks"
                hasData={!!r.units}
              >
                <DataTable
                  label="Units"
                  columns={[
                    ...columns,
                    {
                      id: "actions",
                      header: "",
                      cell: ({ row }) =>
                        row.original.restartable && r.restartEnabled ? (
                          <Button
                            variant="outline"
                            size="sm"
                            onClick={(e) => {
                              e.stopPropagation();
                              setRestart(row.original.name);
                            }}
                          >
                            <RotateCw /> Restart
                          </Button>
                        ) : null,
                    } as ColumnDef<Unit, unknown>,
                  ]}
                  data={r.units ?? []}
                  getRowId={(u) => u.name}
                  searchText={(u) => `${u.name} ${u.description ?? ""}`}
                  searchPlaceholder="Search units…"
                  filters={[
                    {
                      key: "state",
                      label: "State",
                      options: ["active", "failed", "inactive"].map((s) => ({ value: s, label: s })),
                      match: (u, v) => (v === "failed" ? u.failed : u.active === v),
                    },
                  ]}
                  onRefresh={() => void q.refetch()}
                  refreshing={q.isFetching}
                  renderCard={(u) => (
                    <div className="flex flex-col gap-1">
                      <div className="flex items-center justify-between gap-2">
                        <span className="font-semibold">{u.name}</span>
                        <ToneBadge tone={u.failed ? "destructive" : stateTone(u.active)}>
                          {u.active}/{u.sub}
                        </ToneBadge>
                      </div>
                      <span className="text-xs text-muted-foreground">{u.description}</span>
                    </div>
                  )}
                />
                <div className="mt-4 grid max-w-xl gap-1.5">
                  <Label htmlFor="watch">Watched units (comma separated, exact names)</Label>
                  <div className="flex gap-2">
                    <Input
                      id="watch"
                      value={watchText ?? r.watched.join(", ")}
                      placeholder="nginx.service, postgresql.service"
                      onChange={(e) => setWatchText(e.target.value)}
                    />
                    <Button
                      variant="outline"
                      onClick={async () => {
                        try {
                          await api.setWatchedUnits(
                            id!,
                            (watchText ?? "")
                              .split(",")
                              .map((x) => x.trim())
                              .filter(Boolean),
                          );
                          toast.success("Watched units saved");
                          setWatchText(null);
                          refresh();
                        } catch (e) {
                          toast.error((e as Error).message);
                        }
                      }}
                    >
                      Save
                    </Button>
                  </div>
                </div>
                {!r.restartEnabled ? (
                  <p className="mt-3 text-xs text-muted-foreground">
                    Unit restart is off for this device. Turn it on in Settings; allowlisted units:{" "}
                    {r.restartAllowlist.join(", ") || "none"}.
                  </p>
                ) : null}
              </CollectionGate>
            </Panel>
          </>
        )}
      </QueryBoundary>
      <CheckSheet
        check={edit}
        open={open}
        onOpenChange={setOpen}
        onSave={async (c) => {
          if (edit) await api.updateCheck(id!, edit.id, c);
          else await api.createCheck(id!, c);
          toast.success(`Check "${c.name}" saved`);
          refresh();
        }}
      />
      <RestartDialog
        unit={restart}
        deviceId={id ?? ""}
        deviceName={device?.name ?? "this device"}
        onClose={() => {
          setRestart(null);
          refresh();
        }}
      />
    </DevicePage>
  );
}

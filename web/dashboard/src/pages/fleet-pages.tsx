import { useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router";
import type { ColumnDef } from "@tanstack/react-table";
import { BellOff, RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { DataTable } from "@/components/kana/data-table";
import { useDirty } from "@/components/kana/dirty-guard";
import { DummyZone } from "@/components/kana/dummy";
import { OptimisticSwitch } from "@/components/kana/optimistic-switch";
import { LoadingRows, Page, PageHeader, Panel } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { SpecList } from "@/components/kana/spec";
import {
  checkForUpdates,
  getAlerts,
  getFleetSettings,
  getFleetUpdates,
  saveSetting,
  type AlertItem,
  type FleetUpdateRow,
} from "@/lib/api";
import { useDevices, useFixture } from "@/lib/queries";
import { devicePath } from "@/lib/nav";
import { stateTone } from "@/lib/status";

export function FleetAlertsPage() {
  const q = useFixture(["alerts"], getAlerts);
  const [muted, setMuted] = useState<Record<string, boolean>>({});
  const [target, setTarget] = useState<AlertItem | null>(null);
  const [dur, setDur] = useState("1h");
  const columns = useMemo(
    () =>
      [
        {
          id: "device",
          accessorFn: (a) => a.deviceName,
          header: "Device",
          cell: ({ getValue }) => <span className="font-semibold">{getValue() as string}</span>,
        },
        {
          id: "rule",
          accessorFn: (a) => a.rule,
          header: "Rule",
          cell: ({ row }) => (
            <span>
              {row.original.rule}
              <span className="block text-xs text-muted-foreground">{row.original.message}</span>
            </span>
          ),
        },
        {
          id: "sev",
          accessorFn: (a) => a.severity,
          header: "Severity",
          cell: ({ row }) => (
            <ToneBadge tone={row.original.severity === "critical" ? "destructive" : "warning"}>
              {row.original.severity === "critical" ? "Critical" : "Warning"}
            </ToneBadge>
          ),
        },
        {
          id: "since",
          accessorFn: (a) => a.since,
          header: "Since",
          cell: ({ row }) => <RelTime value={row.original.since} />,
        },
        {
          id: "mute",
          header: "",
          enableSorting: false,
          cell: ({ row }) =>
            row.original.muted || muted[row.original.id] ? (
              <ToneBadge tone="muted">Muted</ToneBadge>
            ) : (
              <Button
                variant="outline"
                size="sm"
                onClick={(e) => {
                  e.stopPropagation();
                  setTarget(row.original);
                }}
              >
                <BellOff /> Mute
              </Button>
            ),
        },
      ] as ColumnDef<AlertItem, unknown>[],
    [muted],
  );
  return (
    <Page wide>
      <PageHeader eyebrow="Fleet" title="Alerts" description="Active and muted alerts across all devices" />
      <DummyZone note="Alert evaluation isn't built yet.">
        {q.isPending ? (
          <LoadingRows />
        ) : (
          <DataTable
            label="Alerts"
            columns={columns}
            data={q.data ?? []}
            getRowId={(a) => a.id}
            searchText={(a) => `${a.deviceName} ${a.rule} ${a.message}`}
            searchPlaceholder="Search alerts…"
            filters={[
              {
                key: "severity",
                label: "Severity",
                options: [
                  { value: "critical", label: "Critical" },
                  { value: "warning", label: "Warning" },
                ],
                match: (a, v) => a.severity === v,
              },
            ]}
            onRefresh={() => void q.refetch()}
            refreshing={q.isFetching}
            empty={{ title: "No active alerts" }}
            renderCard={(a) => (
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold">{a.deviceName}</span>
                  <ToneBadge tone={a.severity === "critical" ? "destructive" : "warning"}>
                    {a.severity === "critical" ? "Critical" : "Warning"}
                  </ToneBadge>
                </div>
                <span className="text-[13px]">{a.rule}</span>
                <span className="text-xs text-muted-foreground">{a.message}</span>
                {a.muted || muted[a.id] ? (
                  <ToneBadge tone="muted">Muted</ToneBadge>
                ) : (
                  <span
                    role="button"
                    tabIndex={0}
                    className="inline-flex min-h-10 w-fit items-center gap-1 text-[13px] font-medium text-primary"
                    onClick={(e) => {
                      e.stopPropagation();
                      setTarget(a);
                    }}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.stopPropagation();
                        setTarget(a);
                      }
                    }}
                  >
                    <BellOff className="size-4" /> Mute
                  </span>
                )}
              </div>
            )}
          />
        )}
      </DummyZone>
      <Dialog
        open={!!target}
        onOpenChange={(o) => {
          if (!o) setTarget(null);
        }}
      >
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Mute alert</DialogTitle>
            <DialogDescription>
              {target?.deviceName} · {target?.rule}
            </DialogDescription>
          </DialogHeader>
          <Select value={dur} onValueChange={setDur}>
            <SelectTrigger aria-label="Mute duration">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {["1h", "8h", "24h", "7d"].map((d) => (
                <SelectItem key={d} value={d}>
                  For {d}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <DialogFooter>
            <Button variant="outline" onClick={() => setTarget(null)}>
              Cancel
            </Button>
            <Button
              onClick={() => {
                if (target) {
                  setMuted((m) => ({ ...m, [target.id]: true }));
                  toast.success(`Muted for ${dur} (sample data)`);
                }
                setTarget(null);
              }}
            >
              Mute
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Page>
  );
}

export function FleetUpdatesPage() {
  const q = useFixture(["fleet-updates"], getFleetUpdates);
  const devices = useDevices();
  const nav = useNavigate();
  const columns = useMemo(
    () =>
      [
        {
          id: "device",
          accessorFn: (r) => r.deviceName,
          header: "Device",
          cell: ({ getValue }) => <span className="font-semibold">{getValue() as string}</span>,
        },
        {
          id: "cur",
          accessorFn: (r) => r.current,
          header: "Version",
          cell: ({ getValue }) => <span className="figures">v{getValue() as string}</span>,
        },
        {
          id: "target",
          accessorFn: (r) => r.target,
          header: "Target",
          cell: ({ getValue }) => <span className="figures">v{getValue() as string}</span>,
        },
        {
          id: "state",
          accessorFn: (r) => r.state,
          header: "State",
          cell: ({ row }) => <ToneBadge tone={stateTone(row.original.state)}>{row.original.state}</ToneBadge>,
        },
        {
          id: "checked",
          accessorFn: (r) => r.lastChecked,
          header: "Checked",
          cell: ({ row }) => <RelTime value={row.original.lastChecked} />,
        },
      ] as ColumnDef<FleetUpdateRow, unknown>[],
    [],
  );
  const open = (r: FleetUpdateRow) => {
    const d = devices.data?.find((x) => x.name === r.deviceName);
    if (d) nav(devicePath(d.id, "updates"));
    else toast.info("This sample device isn't in your fleet");
  };
  return (
    <Page wide>
      <PageHeader
        eyebrow="Fleet"
        title="Updates"
        description="Agent versions and rollout state"
        actions={
          <Button
            variant="outline"
            onClick={() =>
              toast.promise(checkForUpdates(), {
                loading: "Checking…",
                success: "Update check queued (sample data)",
                error: "Failed",
              })
            }
          >
            <RefreshCw /> Check for updates
          </Button>
        }
      />
      <DummyZone note="Rollouts aren't built yet.">
        {q.isPending ? (
          <LoadingRows />
        ) : (
          <DataTable
            label="Fleet updates"
            columns={columns}
            data={q.data ?? []}
            getRowId={(r) => r.deviceName}
            searchText={(r) => r.deviceName}
            searchPlaceholder="Search devices…"
            filters={[
              {
                key: "state",
                label: "State",
                options: ["up-to-date", "pending", "failed", "rebooting"].map((s) => ({
                  value: s,
                  label: s,
                })),
                match: (r, v) => r.state === v,
              },
            ]}
            onRowClick={open}
            onRefresh={() => void q.refetch()}
            refreshing={q.isFetching}
            renderCard={(r) => (
              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between">
                  <span className="font-semibold">{r.deviceName}</span>
                  <ToneBadge tone={stateTone(r.state)}>{r.state}</ToneBadge>
                </div>
                <span className="figures text-xs text-muted-foreground">
                  v{r.current} → v{r.target}
                </span>
              </div>
            )}
          />
        )}
      </DummyZone>
    </Page>
  );
}

export function FleetSettingsPage() {
  const q = useFixture(["fleet-settings"], getFleetSettings);
  const nav = useNavigate();
  const [params, setParams] = useSearchParams();
  const tab = params.get("tab") ?? "alerts";
  const [channel, setChannel] = useState<string | null>(null);
  const saved = q.data?.updatePolicy.channel ?? "stable";
  const cur = channel ?? saved;
  const dirty = cur !== saved;
  useDirty("fleet-settings", dirty);
  const s = q.data;
  return (
    <Page>
      <PageHeader
        eyebrow="Fleet"
        title="Settings"
        description="Alert rules, security and the update policy"
      />
      <DummyZone note="Fleet settings aren't stored yet.">
        {q.isPending || !s ? (
          <LoadingRows />
        ) : (
          <Tabs value={tab} onValueChange={(v) => setParams({ tab: v }, { replace: true })}>
            <TabsList className="mb-4">
              <TabsTrigger value="alerts">Alert rules</TabsTrigger>
              <TabsTrigger value="security">Security</TabsTrigger>
              <TabsTrigger value="updates">Update policy</TabsTrigger>
            </TabsList>
            <TabsContent value="alerts">
              <Panel title="Alert rules" description="Each switch saves immediately">
                <ul className="flex flex-col divide-y">
                  {s.alertRules.map((r) => (
                    <li key={r.id} className="flex min-h-14 items-center justify-between gap-4 py-2">
                      <div>
                        <div className="font-semibold">
                          {r.name}{" "}
                          <ToneBadge tone={r.severity === "critical" ? "destructive" : "warning"}>
                            {r.severity}
                          </ToneBadge>
                        </div>
                        <div className="text-xs text-muted-foreground">{r.description}</div>
                      </div>
                      <OptimisticSwitch settingKey={`rule-${r.id}`} label={r.name} initial={r.enabled} />
                    </li>
                  ))}
                </ul>
              </Panel>
            </TabsContent>
            <TabsContent value="security">
              <Panel title="Security" description="Password, two-step sign-in and recovery codes">
                <SpecList
                  items={[
                    ["Two-step sign-in (TOTP)", s.security.totpEnabled ? "on" : "off"],
                    ["Session length", `${s.security.sessionHours} h`],
                    ["Recovery codes left", String(s.security.recoveryCodesLeft)],
                  ]}
                />
                <div className="mt-4 flex flex-wrap gap-2">
                  <Button variant="outline" onClick={() => toast.info("Password change isn't connected yet")}>
                    Change password
                  </Button>
                  <Button variant="outline" onClick={() => nav("/enroll-totp")}>
                    Set up authenticator
                  </Button>
                </div>
              </Panel>
            </TabsContent>
            <TabsContent value="updates">
              <Panel title="Update policy" description="Applies to every device">
                <div className="flex max-w-md flex-col gap-4">
                  <div className="grid gap-1.5">
                    <span className="text-[13px] font-medium">Release channel</span>
                    <Select value={cur} onValueChange={setChannel}>
                      <SelectTrigger aria-label="Release channel">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="stable">Stable</SelectItem>
                        <SelectItem value="beta">Beta</SelectItem>
                      </SelectContent>
                    </Select>
                  </div>
                  <SpecList
                    items={[
                      ["Update window", s.updatePolicy.window],
                      ["Rollout", s.updatePolicy.rolloutOrder],
                    ]}
                  />
                  <div className="flex items-center justify-between gap-4">
                    <div>
                      <div className="font-semibold">Automatic updates</div>
                      <div className="text-xs text-muted-foreground">Install inside the window</div>
                    </div>
                    <OptimisticSwitch
                      settingKey="auto-update"
                      label="Automatic updates"
                      initial={s.updatePolicy.autoUpdate}
                    />
                  </div>
                  <div className="flex gap-2">
                    <Button
                      disabled={!dirty}
                      onClick={async () => {
                        await saveSetting("channel", cur);
                        toast.success(`Channel set to ${cur} (sample data)`);
                        setChannel(null);
                      }}
                    >
                      Save
                    </Button>
                    <Button variant="outline" disabled={!dirty} onClick={() => setChannel(null)}>
                      Discard
                    </Button>
                  </div>
                </div>
              </Panel>
            </TabsContent>
          </Tabs>
        )}
      </DummyZone>
    </Page>
  );
}

import { useEffect, useState } from "react";
import { Download, ExternalLink, RefreshCw, Undo2 } from "lucide-react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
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
import { DevicePage } from "@/components/kana/device-page";
import { QueryBoundary } from "@/components/kana/collection";
import { Panel } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { useCurrentDevice } from "@/hooks/use-device";
import { checkForUpdates, installUpdate, rollbackUpdate, type UpdateStatus } from "@/lib/api";
import { fromUnix, versionLabel } from "@/lib/format";
import { useUpdates } from "@/lib/queries";
import type { Tone } from "@/lib/status";

const phaseLabel: Record<string, string> = {
  verifying: "Verifying the signed release",
  downloading: "Downloading",
  installing: "Installing",
  "health-check": "Restarting and checking health",
};

const outcomeTone: Record<string, Tone> = {
  installed: "success",
  rolled_back: "warning",
  failed: "destructive",
};
const outcomeLabel: Record<string, string> = {
  installed: "Installed",
  rolled_back: "Rolled back",
  failed: "Failed",
};

function StatusBadge({ u }: { u: UpdateStatus }) {
  if (u.install?.state === "running")
    return <ToneBadge tone="accent">{phaseLabel[u.install.phase ?? ""] ?? "Updating"}…</ToneBadge>;
  if (u.lastError) return <ToneBadge tone="warning">Check failed</ToneBadge>;
  if (u.updateAvailable) return <ToneBadge tone="accent">Update available</ToneBadge>;
  return <ToneBadge tone="success">Up to date</ToneBadge>;
}

export function DeviceUpdatesPage() {
  const { id } = useCurrentDevice();
  const q = useUpdates(id);
  const qc = useQueryClient();
  const [confirmRollback, setConfirmRollback] = useState(false);
  const running = q.data?.install?.state === "running";
  const refresh = () => void qc.invalidateQueries({ queryKey: ["updates", id] });

  // Follow a running update closely; the agent restarts during it.
  useEffect(() => {
    if (!running) return;
    const t = setInterval(refresh, 3000);
    return () => clearInterval(t);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [running, id]);

  const check = async () => {
    if (!id) return;
    try {
      const r = await checkForUpdates(id);
      refresh();
      if (r.ok)
        toast.success(
          r.status.updateAvailable
            ? `Version ${r.status.latestVersion} is available`
            : "Spudshell is up to date",
        );
      else toast.error(`Update check failed: ${r.status.lastError ?? "unknown error"}`);
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  const install = async (force: boolean) => {
    if (!id) return;
    try {
      await installUpdate(id, force);
      toast.success("Update started. The device restarts Spudshell and checks it before finishing.");
      refresh();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };
  const rollback = async () => {
    if (!id) return;
    try {
      await rollbackUpdate(id);
      toast.success("Rolled back to the previous version");
      refresh();
    } catch (e) {
      toast.error((e as Error).message);
    }
  };

  return (
    <DevicePage
      actions={
        <Button variant="outline" onClick={() => void check()}>
          <RefreshCw /> Check now
        </Button>
      }
    >
      <QueryBoundary query={q}>
        {(u) => {
          const failedHere = !!u.latestVersion && !!u.install?.badVersions.includes(u.latestVersion);
          return (
            <>
              <Panel
                title="Spudshell"
                description="Releases are signed. The privileged helper verifies each one, installs it, checks the restarted agent and rolls back if it fails."
              >
                <SpecList
                  items={[
                    ["Installed", versionLabel(u.installedVersion)],
                    ["Channel", u.channel],
                    ["Latest", u.latestVersion ? versionLabel(u.latestVersion) : "unknown"],
                    ["Published", u.publishedAt ? <RelTime key="p" value={u.publishedAt} /> : null],
                    [
                      "Last checked",
                      u.lastChecked ? <RelTime key="c" value={fromUnix(u.lastChecked)} /> : "never",
                    ],
                    [
                      "Automatic updates",
                      u.autoUpdate
                        ? u.delayHours > 0
                          ? `On, ${u.delayHours} h after release`
                          : "On"
                        : "Off (change in Settings)",
                    ],
                    [
                      "Next automatic install",
                      u.nextAutoInstall && !failedHere ? (
                        <RelTime key="n" value={fromUnix(u.nextAutoInstall)} />
                      ) : null,
                    ],
                    ["Status", <StatusBadge key="s" u={u} />],
                  ]}
                />
                {u.lastError ? (
                  <p className="mt-3 text-[13px] text-warning">Last error: {u.lastError}</p>
                ) : null}
                {u.install?.state === "failed" || u.install?.state === "rolled_back" ? (
                  <p className="mt-3 text-[13px] text-warning">
                    Last update to {versionLabel(u.install.version ?? "")}{" "}
                    {u.install.state === "failed" ? "failed" : "was rolled back"}: {u.install.error}
                  </p>
                ) : null}
                {failedHere ? (
                  <p className="mt-3 text-[13px] text-warning">
                    {versionLabel(u.latestVersion!)} failed its health check on this device, so it will not be
                    installed automatically.
                  </p>
                ) : null}
                <div className="mt-4 flex flex-wrap items-center gap-3">
                  <Button
                    disabled={!u.updateAvailable || !u.installAvailable || running}
                    title={u.installNote}
                    onClick={() => void install(failedHere)}
                  >
                    <Download /> {failedHere ? "Retry update" : "Install update"}
                  </Button>
                  {u.history.some((h) => h.outcome === "installed") ? (
                    <Button
                      variant="outline"
                      disabled={!u.installAvailable || running}
                      onClick={() => setConfirmRollback(true)}
                    >
                      <Undo2 /> Roll back
                    </Button>
                  ) : null}
                  {u.latestUrl ? (
                    <Button asChild variant="ghost">
                      <a href={u.latestUrl} target="_blank" rel="noopener noreferrer">
                        <ExternalLink /> Release notes
                      </a>
                    </Button>
                  ) : null}
                </div>
                <p className="mt-2 text-xs text-muted-foreground">{u.installNote}</p>
              </Panel>
              <Panel title="History" description="Updates installed, failed or rolled back on this device">
                {u.history.length === 0 ? (
                  <p className="text-[13px] text-muted-foreground">No updates yet.</p>
                ) : (
                  <ul className="divide-y divide-border text-[13px]">
                    {[...u.history].reverse().map((h) => (
                      <li
                        key={`${h.at}-${h.to}`}
                        className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2"
                      >
                        <ToneBadge tone={outcomeTone[h.outcome] ?? "muted"}>
                          {outcomeLabel[h.outcome] ?? h.outcome}
                        </ToneBadge>
                        <span className="font-mono">
                          {versionLabel(h.from)} → {versionLabel(h.to)}
                        </span>
                        <span className="text-muted-foreground">
                          <RelTime value={fromUnix(h.at)} />
                        </span>
                        {h.error ? (
                          <span className="w-full text-xs text-muted-foreground">{h.error}</span>
                        ) : null}
                      </li>
                    ))}
                  </ul>
                )}
              </Panel>
            </>
          );
        }}
      </QueryBoundary>
      <AlertDialog open={confirmRollback} onOpenChange={setConfirmRollback}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Roll back Spudshell?</AlertDialogTitle>
            <AlertDialogDescription>
              The previous version is restored and Spudshell restarts on this device. The current version will
              not be installed automatically again.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Cancel</AlertDialogCancel>
            <AlertDialogAction onClick={() => void rollback()}>Roll back</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </DevicePage>
  );
}

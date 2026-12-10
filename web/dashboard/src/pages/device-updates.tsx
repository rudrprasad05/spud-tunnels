import { ExternalLink, RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { DevicePage } from "@/components/kana/device-page";
import { QueryBoundary } from "@/components/kana/collection";
import { Panel } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { useCurrentDevice } from "@/hooks/use-device";
import { checkForUpdates } from "@/lib/api";
import { fromUnix, versionLabel } from "@/lib/format";
import { useUpdates } from "@/lib/queries";

export function DeviceUpdatesPage() {
  const { id } = useCurrentDevice();
  const q = useUpdates(id);
  const qc = useQueryClient();
  const check = async () => {
    if (!id) return;
    try {
      const r = await checkForUpdates(id);
      void qc.invalidateQueries({ queryKey: ["updates", id] });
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
  return (
    <DevicePage
      actions={
        <Button variant="outline" onClick={() => void check()}>
          <RefreshCw /> Check now
        </Button>
      }
    >
      <QueryBoundary query={q}>
        {(u) => (
          <Panel
            title="Spudshell"
            description="Release status from GitHub Releases. The agent only reads it; it never downloads or installs anything by itself."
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
                  "Status",
                  u.lastError ? (
                    <ToneBadge key="s" tone="warning">
                      Check failed
                    </ToneBadge>
                  ) : u.updateAvailable ? (
                    <ToneBadge key="s" tone="accent">
                      Update available
                    </ToneBadge>
                  ) : (
                    <ToneBadge key="s" tone="success">
                      Up to date
                    </ToneBadge>
                  ),
                ],
              ]}
            />
            {u.lastError ? <p className="mt-3 text-[13px] text-warning">Last error: {u.lastError}</p> : null}
            <div className="mt-4 flex flex-wrap items-center gap-3">
              <Button disabled title={u.installNote}>
                Install update
              </Button>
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
        )}
      </QueryBoundary>
    </DevicePage>
  );
}

import { useState } from "react";
import { WakeButton } from "@/components/kana/wake-button";
import { Link } from "react-router";
import { ChevronDown, MoreHorizontal, Power, PowerOff, RefreshCw, RotateCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { EmptyState, ErrorBanner, LoadingRows, Page, PageHeader } from "@/components/kana/page";
import { DeviceStatusBadge } from "@/components/kana/device-status-badge";
import { PowerDialog } from "@/components/kana/power-dialog";
import { useCurrentDevice } from "@/hooks/use-device";
import { formatUptime, osArch, versionLabel } from "@/lib/format";
import type { PowerAction } from "@/lib/api";
import { useQueryClient } from "@tanstack/react-query";

/** The one layout every device page uses: PageHeader with DEVICE · OS/ARCH eyebrow, then a body. */
export function DevicePage({
  children,
  actions,
  wide,
}: {
  children: React.ReactNode;
  actions?: React.ReactNode;
  wide?: boolean;
}) {
  const { id, device, detail, list } = useCurrentDevice();
  const [power, setPower] = useState<PowerAction | null>(null);
  const qc = useQueryClient();

  if (!device) {
    if (detail.isPending || list.isPending)
      return (
        <Page wide={wide}>
          <LoadingRows rows={5} />
        </Page>
      );
    if (
      detail.isError &&
      detail.error &&
      (detail.error as { status?: number }).status !== 404 &&
      !list.data
    ) {
      return (
        <Page>
          <ErrorBanner
            title="Can't load this device"
            message={detail.error.message}
            onRetry={() => void detail.refetch()}
          />
        </Page>
      );
    }
    return (
      <Page>
        <EmptyState
          title="That device isn't in this fleet"
          description={`No paired device has the ID ${id}.`}
          action={
            <Button asChild variant="outline">
              <Link to="/">Back to fleet overview</Link>
            </Button>
          }
        />
      </Page>
    );
  }
  const desc = [
    device.os && device.osVersion && !device.os.includes(device.osVersion)
      ? `${device.os} ${device.osVersion}`
      : device.os,
    device.uptimeSeconds != null ? `up ${formatUptime(device.uptimeSeconds)}` : null,
    versionLabel(device.agentVersion),
  ]
    .filter(Boolean)
    .join(" · ");
  return (
    <Page wide={wide}>
      <PageHeader
        eyebrow={`Device · ${osArch(device.os, device.architecture)}`}
        title={device.name}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <DeviceStatusBadge device={device} />
            <span>{desc || "No data reported yet"}</span>
          </span>
        }
        actions={
          <>
            {actions}
            {device.wol && device.reachability !== "online" && !device.isHub ? (
              <WakeButton target={device.id} name={device.name} variant="default" />
            ) : null}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline">
                  <Power /> Power <ChevronDown className="text-muted-foreground" />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent className="w-64">
                <DropdownMenuLabel>Device power</DropdownMenuLabel>
                <DropdownMenuItem onSelect={() => setPower("reboot")}>
                  <RotateCw /> Reboot
                </DropdownMenuItem>
                <DropdownMenuItem
                  data-variant="destructive"
                  disabled={device.isHub}
                  onSelect={() => setPower("shutdown")}
                >
                  <PowerOff /> Shut down
                </DropdownMenuItem>
                {device.isHub ? (
                  <>
                    <DropdownMenuSeparator />
                    <p className="px-2.5 py-1.5 text-xs text-muted-foreground">
                      This device serves the dashboard, so it can only be rebooted.
                    </p>
                  </>
                ) : null}
                {!device.optins.reboot ? (
                  <>
                    <DropdownMenuSeparator />
                    <p className="px-2.5 py-1.5 text-xs text-muted-foreground">
                      Power actions are off. Turn them on in Settings.
                    </p>
                  </>
                ) : null}
              </DropdownMenuContent>
            </DropdownMenu>
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline" size="icon" aria-label="More actions">
                  <MoreHorizontal />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem onSelect={() => void qc.invalidateQueries()}>
                  <RefreshCw /> Refresh data
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </>
        }
      />
      {children}
      <PowerDialog device={device} action={power} onOpenChange={(o) => !o && setPower(null)} />
    </Page>
  );
}

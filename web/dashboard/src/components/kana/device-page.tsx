import { useState } from "react";
import { WakeButton } from "@/components/kana/wake-button";
import { Link } from "react-router";
import { MoreHorizontal, Power, RefreshCw } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { EmptyState, ErrorBanner, LoadingRows, Page, PageHeader } from "@/components/kana/page";
import { StatusBadge } from "@/components/kana/status";
import { RebootDialog } from "@/components/kana/reboot-dialog";
import { useCurrentDevice } from "@/hooks/use-device";
import { formatUptime, osArch, versionLabel } from "@/lib/format";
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
  const { id, device, detail, list, status } = useCurrentDevice();
  const [reboot, setReboot] = useState(false);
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
            {status ? <StatusBadge status={status} /> : null}
            <span>{desc || "No data reported yet"}</span>
          </span>
        }
        actions={
          <>
            {actions}
            {device.wol && device.reachability !== "online" && !device.isHub ? (
              <WakeButton target={device.id} name={device.name} variant="default" />
            ) : null}
            <Button variant="outline" onClick={() => setReboot(true)}>
              <Power /> Reboot
            </Button>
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
      <RebootDialog device={device} open={reboot} onOpenChange={setReboot} />
    </Page>
  );
}

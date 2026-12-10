import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { Button } from "@/components/ui/button";
import { DataTable } from "@/components/kana/data-table";
import { DevicePage } from "@/components/kana/device-page";
import { DummyZone } from "@/components/kana/dummy";
import { LoadingRows } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { SpecList } from "@/components/kana/spec";
import { useCurrentDevice } from "@/hooks/use-device";
import { checkForUpdates, getUpdates, type UpdateItem } from "@/lib/api";
import { useFixture } from "@/lib/queries";
import { stateTone } from "@/lib/status";

export function DeviceUpdatesPage() {
  const { id } = useCurrentDevice();
  const q = useFixture(["updates", id ?? ""], () => getUpdates(id ?? ""));
  const [sel, setSel] = useState<UpdateItem | null>(null);
  const columns = useMemo(
    () =>
      [
        {
          id: "name",
          accessorFn: (u) => u.name,
          header: "Package",
          cell: ({ row }) => (
            <span>
              <span className="font-semibold">{row.original.name}</span>{" "}
              <span className="text-xs text-muted-foreground">{row.original.kind}</span>
            </span>
          ),
        },
        {
          id: "current",
          accessorFn: (u) => u.current,
          header: "Installed",
          cell: ({ getValue }) => <span className="figures">{getValue() as string}</span>,
        },
        {
          id: "available",
          accessorFn: (u) => u.available,
          header: "Available",
          cell: ({ getValue }) => <span className="figures">{getValue() as string}</span>,
        },
        {
          id: "status",
          accessorFn: (u) => u.status,
          header: "Status",
          cell: ({ row }) => (
            <ToneBadge tone={stateTone(row.original.status)}>
              {row.original.status === "ok"
                ? "Installed"
                : row.original.status === "failed"
                  ? "Failed"
                  : "Pending"}
            </ToneBadge>
          ),
        },
        {
          id: "reboot",
          accessorFn: (u) => String(u.rebootRequired),
          header: "Reboot",
          cell: ({ row }) =>
            row.original.rebootRequired ? (
              <ToneBadge tone="warning">Required</ToneBadge>
            ) : (
              <span className="text-muted-foreground">No</span>
            ),
        },
      ] as ColumnDef<UpdateItem, unknown>[],
    [],
  );
  return (
    <DevicePage
      wide
      actions={
        <Button
          variant="outline"
          onClick={() =>
            toast.promise(checkForUpdates(), {
              loading: "Checking for updates…",
              success: "Update check queued (sample data)",
              error: "Update check failed",
            })
          }
        >
          <RefreshCw /> Check for updates
        </Button>
      }
    >
      <DummyZone note="Update management needs the update service.">
        {q.isPending ? (
          <LoadingRows />
        ) : (
          <DataTable
            label="Updates"
            columns={columns}
            data={q.data ?? []}
            getRowId={(u) => u.id}
            searchText={(u) => u.name}
            searchPlaceholder="Search updates…"
            filters={[
              {
                key: "status",
                label: "Status",
                options: [
                  { value: "pending", label: "Pending" },
                  { value: "failed", label: "Failed" },
                  { value: "ok", label: "Installed" },
                ],
                match: (u, v) => u.status === v,
              },
            ]}
            onRowClick={setSel}
            onRefresh={() => void q.refetch()}
            refreshing={q.isFetching}
            renderCard={(u) => (
              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold">{u.name}</span>
                  <ToneBadge tone={stateTone(u.status)}>{u.status}</ToneBadge>
                </div>
                <span className="figures text-xs text-muted-foreground">
                  {u.current} → {u.available}
                </span>
                {u.rebootRequired ? <span className="text-xs text-warning">Reboot required</span> : null}
              </div>
            )}
          />
        )}
      </DummyZone>
      <Sheet
        open={!!sel}
        onOpenChange={(o) => {
          if (!o) setSel(null);
        }}
      >
        <SheetContent>
          {sel ? (
            <>
              <SheetHeader>
                <SheetTitle>{sel.name}</SheetTitle>
                <SheetDescription>
                  {sel.kind === "agent" ? "Spudshell agent" : "System package"}
                </SheetDescription>
              </SheetHeader>
              <div className="px-5 pb-5">
                <SpecList
                  items={[
                    ["Installed", sel.current],
                    ["Available", sel.available],
                    ["Status", sel.status],
                    ["Reboot", sel.rebootRequired ? "required" : "not needed"],
                  ]}
                />
              </div>
            </>
          ) : null}
        </SheetContent>
      </Sheet>
    </DevicePage>
  );
}

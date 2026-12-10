import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { Boxes } from "lucide-react";
import { DataTable } from "@/components/kana/data-table";
import { DevicePage } from "@/components/kana/device-page";
import { DummyZone } from "@/components/kana/dummy";
import { LoadingRows } from "@/components/kana/page";
import { SpecList } from "@/components/kana/spec";
import { ToneBadge } from "@/components/kana/status";
import { Sheet, SheetContent, SheetDescription, SheetHeader, SheetTitle } from "@/components/ui/sheet";
import { useCurrentDevice } from "@/hooks/use-device";
import { getDockerContainers, type DockerContainer } from "@/lib/api";
import { formatBytes } from "@/lib/format";
import { useFixture } from "@/lib/queries";
import { stateTone } from "@/lib/status";

export function DeviceDockerPage() {
  const { id } = useCurrentDevice();
  const q = useFixture(["docker", id ?? ""], () => getDockerContainers(id ?? ""));
  const [sel, setSel] = useState<DockerContainer | null>(null);
  const columns = useMemo(
    () =>
      [
        {
          id: "name",
          accessorFn: (c) => c.name,
          header: "Container",
          cell: ({ row }) => (
            <span className="flex items-center gap-2">
              <Boxes className="size-4 text-muted-foreground" aria-hidden />
              <span className="font-semibold">{row.original.name}</span>
            </span>
          ),
        },
        {
          id: "state",
          accessorFn: (c) => c.state,
          header: "State",
          cell: ({ row }) => <ToneBadge tone={stateTone(row.original.state)}>{row.original.state}</ToneBadge>,
        },
        {
          id: "image",
          accessorFn: (c) => c.image,
          header: "Image",
          cell: ({ getValue }) => <span className="figures text-xs">{getValue() as string}</span>,
        },
        {
          id: "cpu",
          accessorFn: (c) => c.cpuPercent,
          header: "CPU",
          cell: ({ getValue }) => <span className="figures">{(getValue() as number).toFixed(1)}%</span>,
        },
        {
          id: "mem",
          accessorFn: (c) => c.memoryBytes,
          header: "Memory",
          cell: ({ getValue }) => <span className="figures">{formatBytes(getValue() as number)}</span>,
        },
      ] as ColumnDef<DockerContainer, unknown>[],
    [],
  );
  return (
    <DevicePage wide>
      <DummyZone note="Docker data comes from a collector that isn't wired up yet.">
        {q.isPending ? (
          <LoadingRows />
        ) : (
          <DataTable
            label="Containers"
            columns={columns}
            data={q.data ?? []}
            getRowId={(c) => c.id}
            searchText={(c) => `${c.name} ${c.image}`}
            searchPlaceholder="Search containers…"
            filters={[
              {
                key: "state",
                label: "State",
                options: ["running", "exited", "restarting", "unhealthy"].map((s) => ({
                  value: s,
                  label: s,
                })),
                match: (c, v) => c.state === v,
              },
            ]}
            onRowClick={setSel}
            onRefresh={() => void q.refetch()}
            refreshing={q.isFetching}
            renderCard={(c) => (
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold">{c.name}</span>
                  <ToneBadge tone={stateTone(c.state)}>{c.state}</ToneBadge>
                </div>
                <span className="figures text-xs text-muted-foreground">{c.image}</span>
                <span className="figures text-xs">
                  CPU {c.cpuPercent.toFixed(1)}% · {formatBytes(c.memoryBytes)}
                </span>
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
                <SheetDescription>{sel.status}</SheetDescription>
              </SheetHeader>
              <div className="px-5 pb-5">
                <SpecList
                  items={[
                    ["ID", sel.id],
                    ["Image", sel.image],
                    ["State", sel.state],
                    ["Restarts", String(sel.restartCount)],
                    ["Ports", sel.ports.join(", ") || "none"],
                    ["CPU", `${sel.cpuPercent.toFixed(1)}%`],
                    ["Memory", formatBytes(sel.memoryBytes)],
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

import { useMemo, useState } from "react";
import type { ColumnDef } from "@tanstack/react-table";
import { Plus } from "lucide-react";
import { toast } from "sonner";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { DataTable } from "@/components/kana/data-table";
import { DevicePage } from "@/components/kana/device-page";
import { useDirty } from "@/components/kana/dirty-guard";
import { DummyZone } from "@/components/kana/dummy";
import { LoadingRows } from "@/components/kana/page";
import { ToneBadge } from "@/components/kana/status";
import { RelTime } from "@/components/kana/time";
import { useCurrentDevice } from "@/hooks/use-device";
import { getServices, type ServiceUnit } from "@/lib/api";
import { useFixture } from "@/lib/queries";
import { stateTone } from "@/lib/status";

const schema = z.object({
  name: z.string().min(1, "Give the check a name").max(60),
  target: z.string().min(1, "Enter a unit or address").max(120),
});
type Form = z.infer<typeof schema>;

function CheckSheet({
  open,
  onOpenChange,
  onAdd,
}: {
  open: boolean;
  onOpenChange: (o: boolean) => void;
  onAdd: (f: Form) => void;
}) {
  const f = useForm<Form>({ resolver: zodResolver(schema), defaultValues: { name: "", target: "" } });
  useDirty("check-sheet", open && f.formState.isDirty);
  const close = (o: boolean) => {
    if (!o) f.reset();
    onOpenChange(o);
  };
  return (
    <Sheet open={open} onOpenChange={close}>
      <SheetContent>
        <form
          onSubmit={f.handleSubmit((v) => {
            onAdd(v);
            f.reset();
            onOpenChange(false);
          })}
          className="flex min-h-0 flex-1 flex-col gap-4"
        >
          <SheetHeader>
            <SheetTitle>Add check</SheetTitle>
            <SheetDescription>
              Watch a systemd unit or an address. Sample data: nothing is saved to the device.
            </SheetDescription>
          </SheetHeader>
          <div className="flex flex-col gap-4 px-5">
            <div className="grid gap-1.5">
              <Label htmlFor="c-name">Name</Label>
              <Input id="c-name" aria-invalid={!!f.formState.errors.name} {...f.register("name")} />
              {f.formState.errors.name ? (
                <p className="text-xs text-destructive">{f.formState.errors.name.message}</p>
              ) : null}
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="c-target">Unit or address</Label>
              <Input
                id="c-target"
                placeholder="nginx.service or 192.0.2.10:443"
                aria-invalid={!!f.formState.errors.target}
                {...f.register("target")}
              />
              {f.formState.errors.target ? (
                <p className="text-xs text-destructive">{f.formState.errors.target.message}</p>
              ) : null}
            </div>
          </div>
          <SheetFooter>
            <Button type="button" variant="outline" onClick={() => close(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={!f.formState.isDirty}>
              Save
            </Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  );
}

export function DeviceServicesPage() {
  const { id } = useCurrentDevice();
  const q = useFixture(["services", id ?? ""], () => getServices(id ?? ""));
  const [extra, setExtra] = useState<ServiceUnit[]>([]);
  const [open, setOpen] = useState(false);
  const data = useMemo(() => [...(q.data ?? []), ...extra], [q.data, extra]);
  const columns = useMemo(
    () =>
      [
        {
          id: "name",
          accessorFn: (s) => s.name,
          header: "Name",
          cell: ({ getValue }) => <span className="font-semibold">{getValue() as string}</span>,
        },
        {
          id: "kind",
          accessorFn: (s) => s.kind,
          header: "Type",
          cell: ({ getValue }) => <span className="text-muted-foreground">{getValue() as string}</span>,
        },
        {
          id: "state",
          accessorFn: (s) => s.state,
          header: "State",
          cell: ({ row }) => <ToneBadge tone={stateTone(row.original.state)}>{row.original.state}</ToneBadge>,
        },
        {
          id: "detail",
          accessorFn: (s) => s.detail,
          header: "Detail",
          cell: ({ getValue }) => <span className="text-muted-foreground">{getValue() as string}</span>,
        },
        {
          id: "checked",
          accessorFn: (s) => s.lastChecked,
          header: "Checked",
          cell: ({ row }) => <RelTime value={row.original.lastChecked} />,
        },
      ] as ColumnDef<ServiceUnit, unknown>[],
    [],
  );
  return (
    <DevicePage
      wide
      actions={
        <Button variant="outline" onClick={() => setOpen(true)}>
          <Plus /> Add check
        </Button>
      }
    >
      <DummyZone note="Units and health checks aren't collected yet.">
        {q.isPending ? (
          <LoadingRows />
        ) : (
          <DataTable
            label="Services and checks"
            columns={columns}
            data={data}
            getRowId={(s) => s.id}
            searchText={(s) => `${s.name} ${s.detail}`}
            searchPlaceholder="Search services…"
            filters={[
              {
                key: "state",
                label: "State",
                options: ["active", "failed", "inactive", "passing", "failing"].map((s) => ({
                  value: s,
                  label: s,
                })),
                match: (s, v) => s.state === v,
              },
            ]}
            onRefresh={() => void q.refetch()}
            refreshing={q.isFetching}
            renderCard={(s) => (
              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2">
                  <span className="font-semibold">{s.name}</span>
                  <ToneBadge tone={stateTone(s.state)}>{s.state}</ToneBadge>
                </div>
                <span className="text-xs text-muted-foreground">{s.detail}</span>
              </div>
            )}
          />
        )}
      </DummyZone>
      <CheckSheet
        open={open}
        onOpenChange={setOpen}
        onAdd={(f) => {
          setExtra((e) => [
            ...e,
            {
              id: `x${e.length}`,
              name: f.name,
              kind: "check",
              state: "passing",
              detail: f.target,
              lastChecked: new Date().toISOString(),
            },
          ]);
          toast.success(`Check "${f.name}" added (sample data)`);
        }}
      />
    </DevicePage>
  );
}

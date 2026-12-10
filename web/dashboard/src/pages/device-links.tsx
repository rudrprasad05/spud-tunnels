import { useState } from "react";
import { ExternalLink, Pencil, Plus, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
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
import { DevicePage } from "@/components/kana/device-page";
import { useDirty } from "@/components/kana/dirty-guard";
import { EmptyState, ErrorBanner, LoadingRows, Panel } from "@/components/kana/page";
import { useCurrentDevice } from "@/hooks/use-device";
import * as api from "@/lib/api";
import type { ServiceLink } from "@/lib/api";
import { useLinkSuggestions, useLinks } from "@/lib/queries";
import { useQueryClient } from "@tanstack/react-query";

const schema = z.object({
  label: z.string().min(1, "Give the link a label").max(40),
  scheme: z.enum(["http", "https"]),
  port: z.number({ error: "Enter a port" }).int().min(1, "1–65535").max(65535, "1–65535"),
  path: z
    .string()
    .max(120)
    .refine((p) => p === "" || p.startsWith("/"), "Path must start with /"),
});
type Form = z.infer<typeof schema>;

function LinkSheet({
  link,
  open,
  onOpenChange,
  onSave,
}: {
  link: ServiceLink | null;
  open: boolean;
  onOpenChange: (o: boolean) => void;
  onSave: (f: Form) => void;
}) {
  const f = useForm<Form>({
    resolver: zodResolver(schema),
    values: link
      ? { label: link.label, scheme: link.scheme, port: link.port, path: link.path }
      : { label: "", scheme: "http", port: 80, path: "/" },
  });
  useDirty("link-sheet", open && f.formState.isDirty);
  const e = f.formState.errors;
  return (
    <Sheet
      open={open}
      onOpenChange={(o) => {
        if (!o) f.reset();
        onOpenChange(o);
      }}
    >
      <SheetContent>
        <form
          onSubmit={f.handleSubmit((v) => {
            onSave(v);
            onOpenChange(false);
          })}
          className="flex min-h-0 flex-1 flex-col gap-4"
        >
          <SheetHeader>
            <SheetTitle>{link ? "Edit link" : "Add link"}</SheetTitle>
            <SheetDescription>Links resolve against this device's name.</SheetDescription>
          </SheetHeader>
          <div className="flex flex-col gap-4 px-5">
            <div className="grid gap-1.5">
              <Label htmlFor="l-label">Label</Label>
              <Input id="l-label" aria-invalid={!!e.label} {...f.register("label")} />
              {e.label ? <p className="text-xs text-destructive">{e.label.message}</p> : null}
            </div>
            <div className="grid grid-cols-2 gap-3">
              <div className="grid gap-1.5">
                <Label>Scheme</Label>
                <Select
                  value={f.watch("scheme")}
                  onValueChange={(v) => f.setValue("scheme", v as "http" | "https", { shouldDirty: true })}
                >
                  <SelectTrigger>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="http">http</SelectItem>
                    <SelectItem value="https">https</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="l-port">Port</Label>
                <Input
                  id="l-port"
                  type="number"
                  inputMode="numeric"
                  aria-invalid={!!e.port}
                  {...f.register("port", { valueAsNumber: true })}
                />
                {e.port ? <p className="text-xs text-destructive">{e.port.message}</p> : null}
              </div>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="l-path">Path</Label>
              <Input id="l-path" aria-invalid={!!e.path} {...f.register("path")} />
              {e.path ? <p className="text-xs text-destructive">{e.path.message}</p> : null}
            </div>
          </div>
          <SheetFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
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

export function DeviceLinksPage() {
  const { id, device } = useCurrentDevice();
  const q = useLinks(id);
  const sug = useLinkSuggestions(id);
  const qc = useQueryClient();
  const [edit, setEdit] = useState<ServiceLink | null>(null);
  const [draft, setDraft] = useState<Partial<ServiceLink> | null>(null);
  const [open, setOpen] = useState(false);
  const links = q.data?.links ?? [];
  const host =
    device?.transport?.dnsName?.replace(/\.$/, "") ??
    device?.transport?.addresses?.[0] ??
    device?.hostname ??
    "device";
  const refresh = () => void qc.invalidateQueries({ queryKey: ["links", id] });
  const apply = async (f: Form) => {
    if (!id) return;
    try {
      if (edit) await api.updateLink(id, edit.id, f);
      else await api.createLink(id, f);
      toast.success(`Link "${f.label}" saved on this device`);
      refresh();
    } catch (e) {
      toast.error(`Couldn't save the link: ${(e as Error).message}`);
    }
  };
  return (
    <DevicePage
      actions={
        <Button
          variant="outline"
          onClick={() => {
            setEdit(null);
            setDraft(null);
            setOpen(true);
          }}
        >
          <Plus /> Add link
        </Button>
      }
    >
      <Panel title="Service links" description={`Shortcuts to services on ${device?.name ?? "this device"}`}>
        {q.isPending ? (
          <LoadingRows />
        ) : q.isError ? (
          <ErrorBanner
            title="Couldn't load links"
            message={q.error.message}
            onRetry={() => void q.refetch()}
          />
        ) : links.length === 0 ? (
          <EmptyState
            title="No links yet"
            description="Add a link to reach a service by name instead of remembering its port."
          />
        ) : (
          <ul className="flex flex-col divide-y">
            {links.map((l) => (
              <li key={l.id} className="flex min-h-12 items-center gap-2 py-2">
                <div className="leader min-w-0 flex-1 text-[13px]">
                  <span className="font-semibold">{l.label}</span>
                  <span className="figures truncate text-xs">
                    {l.scheme}://{host}:{l.port}
                    {l.path}
                  </span>
                </div>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`Edit ${l.label}`}
                  onClick={() => {
                    setEdit(l);
                    setOpen(true);
                  }}
                >
                  <Pencil />
                </Button>
                <Button
                  variant="ghost"
                  size="icon"
                  aria-label={`Remove ${l.label}`}
                  onClick={async () => {
                    try {
                      await api.deleteLink(id!, l.id);
                      toast.success(`Link "${l.label}" removed`);
                      refresh();
                    } catch (e) {
                      toast.error((e as Error).message);
                    }
                  }}
                >
                  <Trash2 />
                </Button>
                <Button variant="ghost" size="icon" aria-label={`Open ${l.label}`} asChild>
                  <a
                    href={`${l.scheme}://${host}:${l.port}${l.path}`}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    <ExternalLink />
                  </a>
                </Button>
              </li>
            ))}
          </ul>
        )}
      </Panel>
      {sug.data && sug.data.collection.state === "supported" && sug.data.suggestions.length > 0 ? (
        <Panel
          title="Suggestions"
          description="Ports on this device that answered like a web page. Nothing is saved until you add it."
        >
          <ul className="flex flex-col divide-y">
            {sug.data.suggestions.map((x) => (
              <li key={x.port} className="flex items-center justify-between gap-2 py-2 text-[13px]">
                <span>
                  <span className="figures">
                    {x.scheme}://:{x.port}
                  </span>{" "}
                  {x.title ? <span className="text-muted-foreground">· {x.title}</span> : null}
                </span>
                <Button
                  variant="outline"
                  size="sm"
                  onClick={() => {
                    setEdit(null);
                    setDraft({
                      label: x.title ?? `Port ${x.port}`,
                      scheme: x.scheme as "http" | "https",
                      port: x.port,
                      path: "/",
                    });
                    setOpen(true);
                  }}
                >
                  Add
                </Button>
              </li>
            ))}
          </ul>
        </Panel>
      ) : null}
      <LinkSheet
        link={edit ?? (draft as ServiceLink | null)}
        open={open}
        onOpenChange={setOpen}
        onSave={(f) => void apply(f)}
      />
    </DevicePage>
  );
}

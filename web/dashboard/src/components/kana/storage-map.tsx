import { useState } from "react";
import { Link } from "react-router";
import { ArchiveRestore, File, Folder, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { Button } from "@/components/ui/button";
import { Input, Label } from "@/components/ui/input";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import { QueryBoundary } from "@/components/kana/collection";
import { EmptyState, ErrorBanner, Panel } from "@/components/kana/page";
import { Sunburst } from "@/components/kana/sunburst";
import { RelTime } from "@/components/kana/time";
import * as api from "@/lib/api";
import { formatBytes, fromUnix } from "@/lib/format";
import { useStorageMap, useTrash } from "@/lib/queries";

type Device = { id: string; name: string };

/** Confirmation that requires the item's name to be typed. */
function ConfirmName({
  name,
  title,
  description,
  action,
  onConfirm,
  onClose,
}: {
  name: string;
  title: string;
  description: React.ReactNode;
  action: string;
  onConfirm: (typed: string) => Promise<void>;
  onClose: () => void;
}) {
  const [typed, setTyped] = useState("");
  const [busy, setBusy] = useState(false);
  const matches = typed === name;
  return (
    <AlertDialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{description}</AlertDialogDescription>
        </AlertDialogHeader>
        <form
          className="grid gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            if (!matches || busy) return;
            setBusy(true);
            void onConfirm(typed).finally(() => setBusy(false));
          }}
        >
          <Label htmlFor="storage-confirm">
            Type <span className="figures break-all">{name}</span> to confirm
          </Label>
          <Input
            id="storage-confirm"
            autoComplete="off"
            autoFocus
            value={typed}
            onChange={(e) => setTyped(e.target.value)}
          />
          <AlertDialogFooter className="mt-2">
            <AlertDialogCancel type="button" disabled={busy}>
              Cancel
            </AlertDialogCancel>
            <Button type="submit" variant="destructive" disabled={!matches || busy}>
              {busy ? "Working…" : action}
            </Button>
          </AlertDialogFooter>
        </form>
      </AlertDialogContent>
    </AlertDialog>
  );
}

const parentOf = (p: string) => p.slice(0, p.lastIndexOf("/")) || "/";

export function StorageMapSection({ device }: { device: Device }) {
  const qc = useQueryClient();
  const [path, setPath] = useState("");
  const [root, setRoot] = useState("");
  const [deleting, setDeleting] = useState<api.StorageNode | null>(null);
  const [purging, setPurging] = useState<api.TrashItem | null>(null);
  const q = useStorageMap(device.id, path);
  const deleteEnabled = !!q.data?.deleteEnabled;
  const trash = useTrash(device.id, deleteEnabled);
  const settings = `/d/${encodeURIComponent(device.id)}/settings`;

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: ["storage-map", device.id] });
    void qc.invalidateQueries({ queryKey: ["trash", device.id] });
  };
  /** Runs one change and reports how it went. */
  const act = async (work: () => Promise<{ dryRun?: boolean }>, done: string) => {
    try {
      const r = await work();
      toast.success(r.dryRun ? "Helper is in dry-run mode, nothing changed" : done);
      setDeleting(null);
      setPurging(null);
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      refresh();
    }
  };
  const scan = async (target: string) => {
    try {
      await api.scanStorage(device.id, target);
      setPath("");
    } catch (e) {
      toast.error((e as Error).message);
    } finally {
      refresh();
    }
  };

  return (
    <>
      <Panel title="Storage map" description="What is using the disk, scanned when you ask">
        <QueryBoundary query={q}>
          {(r) => {
            if (!r.enabled)
              return (
                <EmptyState
                  title="The storage map is off"
                  description="Turn on “Storage map” in Settings to scan this device."
                  action={
                    <Button asChild variant="outline">
                      <Link to={settings}>Open device settings</Link>
                    </Button>
                  }
                />
              );
            const v = r.view;
            if (!v) return <ErrorBanner message={r.error} onRetry={() => void q.refetch()} />;
            const chosen = root || v.root || v.roots[0] || "/";
            const node = v.node;
            const at = node?.path ?? v.root ?? "";
            const up = at && at !== v.root ? () => setPath(parentOf(at)) : undefined;
            return (
              <div className="flex flex-col gap-4">
                <div className="flex flex-wrap items-center gap-2">
                  <select
                    aria-label="Folder to scan"
                    className="min-h-10 rounded-md border bg-card px-2.5 text-[13px]"
                    value={chosen}
                    onChange={(e) => setRoot(e.target.value)}
                  >
                    {v.roots.map((p) => (
                      <option key={p} value={p}>
                        {p}
                      </option>
                    ))}
                  </select>
                  <Button
                    variant="outline"
                    disabled={v.state === "running"}
                    onClick={() => void scan(chosen)}
                  >
                    {v.state === "running" ? "Scanning…" : "Scan"}
                  </Button>
                  <p role="status" className="text-xs text-muted-foreground">
                    {v.state === "running" ? (
                      `${v.seen.toLocaleString()} entries so far`
                    ) : v.state === "done" ? (
                      <>
                        Scanned <RelTime value={fromUnix(v.finishedAt)} />
                        {v.skipped ? ` · ${v.skipped.toLocaleString()} entries could not be read` : ""}
                        {v.truncated ? " · very large tree, some folders are grouped" : ""}
                      </>
                    ) : v.state === "failed" ? (
                      `The scan failed: ${v.error}`
                    ) : null}
                  </p>
                </div>
                {deleteEnabled && v.allowlist.length === 0 ? (
                  <p className="text-xs text-muted-foreground">
                    Nothing can be deleted yet. On this device, run{" "}
                    <code className="figures">sudo spudshell actions allow-delete /path/to/folder</code>.
                  </p>
                ) : null}
                {node ? (
                  <div className="grid gap-6 lg:grid-cols-2">
                    <Sunburst node={node} onOpen={setPath} onUp={up} />
                    <div className="min-w-0">
                      <div className="mb-2 flex items-center justify-between gap-2">
                        <span className="figures min-w-0 break-all text-[13px] font-semibold">{at}</span>
                        {up ? (
                          <Button variant="ghost" size="sm" onClick={up}>
                            Up
                          </Button>
                        ) : null}
                      </div>
                      <ul className="flex max-h-96 flex-col divide-y overflow-y-auto">
                        {(node.children ?? []).map((c, i) => (
                          <li
                            key={c.path ?? `other-${i}`}
                            className="grid grid-cols-[auto_1fr_auto_auto] items-center gap-2 py-1.5 text-[13px]"
                          >
                            {c.dir ? (
                              <Folder className="size-4 text-muted-foreground" aria-label="Folder" />
                            ) : (
                              <File className="size-4 text-muted-foreground" aria-label="File" />
                            )}
                            {c.dir && c.path ? (
                              <button
                                type="button"
                                className="min-h-10 truncate text-left font-semibold hover:underline md:min-h-8"
                                onClick={() => setPath(c.path!)}
                              >
                                {c.name}
                              </button>
                            ) : (
                              <span className={c.other ? "text-muted-foreground" : "truncate"}>{c.name}</span>
                            )}
                            <span className="figures text-xs">{formatBytes(c.bytes)}</span>
                            {deleteEnabled && c.deletable ? (
                              <Button
                                variant="ghost"
                                size="icon"
                                className="text-muted-foreground hover:text-destructive"
                                aria-label={`Move ${c.name} to trash`}
                                title="Move to trash"
                                onClick={() => setDeleting(c)}
                              >
                                <Trash2 />
                              </Button>
                            ) : (
                              <span className="size-10 md:size-9" />
                            )}
                          </li>
                        ))}
                      </ul>
                    </div>
                  </div>
                ) : null}
              </div>
            );
          }}
        </QueryBoundary>
      </Panel>
      {deleteEnabled ? (
        <Panel title="Trash" description="Space is freed only when you delete an item permanently">
          <QueryBoundary query={trash} rows={2}>
            {({ items }) =>
              items.length === 0 ? (
                <p className="text-[13px] text-muted-foreground">The trash is empty.</p>
              ) : (
                <ul className="flex flex-col divide-y">
                  {items.map((t) => (
                    <li key={t.id} className="flex flex-wrap items-center gap-2 py-2 text-[13px]">
                      <span className="min-w-0 flex-1">
                        <span className="figures block break-all">{t.path}</span>
                        <span className="text-xs text-muted-foreground">
                          {formatBytes(t.bytes)} · <RelTime value={fromUnix(t.trashedAt)} />
                        </span>
                      </span>
                      <Button
                        variant="outline"
                        size="sm"
                        onClick={() => void act(() => api.restoreTrash(device.id, t), `${t.name} restored`)}
                      >
                        <ArchiveRestore /> Restore
                      </Button>
                      <Button variant="destructive" size="sm" onClick={() => setPurging(t)}>
                        Delete permanently
                      </Button>
                    </li>
                  ))}
                </ul>
              )
            }
          </QueryBoundary>
        </Panel>
      ) : null}
      {deleting ? (
        <ConfirmName
          name={deleting.name}
          title={`Move ${deleting.name} to the trash?`}
          description={
            <>
              <span className="figures break-all">{deleting.path}</span> ({formatBytes(deleting.bytes)}) on{" "}
              {device.name} · ID <span className="figures break-all">{device.id}</span>. Programs using it may
              stop working. You can restore it from the trash.
            </>
          }
          action="Move to trash"
          onConfirm={(typed) =>
            act(() => api.trashPath(device.id, deleting, typed), `${deleting.name} moved to the trash`)
          }
          onClose={() => setDeleting(null)}
        />
      ) : null}
      {purging ? (
        <ConfirmName
          name={purging.name}
          title={`Permanently delete ${purging.name}?`}
          description={
            <>
              <span className="figures break-all">{purging.path}</span> ({formatBytes(purging.bytes)}) on{" "}
              {device.name} · ID <span className="figures break-all">{device.id}</span>. This cannot be
              undone.
            </>
          }
          action="Delete permanently"
          onConfirm={(typed) =>
            act(() => api.purgeTrash(device.id, purging, typed), `${purging.name} deleted`)
          }
          onClose={() => setPurging(null)}
        />
      ) : null}
    </>
  );
}

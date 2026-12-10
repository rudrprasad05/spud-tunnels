import { useEffect, useRef, useState } from "react";
import {
  DndContext,
  KeyboardSensor,
  PointerSensor,
  closestCenter,
  useSensor,
  useSensors,
  type DragEndEvent,
} from "@dnd-kit/core";
import {
  SortableContext,
  arrayMove,
  rectSortingStrategy,
  sortableKeyboardCoordinates,
  useSortable,
} from "@dnd-kit/sortable";
import { CSS } from "@dnd-kit/utilities";
import { toast } from "sonner";
import {
  Copy,
  Download,
  FileJson,
  Upload,
  GripVertical,
  LayoutDashboard,
  MoreHorizontal,
  Pencil,
  Plus,
  RotateCcw,
  Save,
  Settings2,
  Trash2,
  X,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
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
import { Input, Label } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { DevicePage } from "@/components/kana/device-page";
import { EmptyState, ErrorBanner, LoadingRows, Panel } from "@/components/kana/page";
import { useDirty } from "@/components/kana/dirty-guard";
import { CATALOG, WidgetBody, widgetDef, type WidgetCtx } from "@/components/kana/widgets";
import { useCurrentDevice } from "@/hooks/use-device";
import { useDeviceMetrics, useLayout, useMetricHistory } from "@/lib/queries";
import { useQueryClient } from "@tanstack/react-query";
import * as api from "@/lib/api";
import type { Layout, WidgetInstance } from "@/lib/api";
const newId = () => `w-${Math.random().toString(36).slice(2, 9)}`;
import { cn } from "@/lib/utils";

const GAP = 16;
const ROW = 140;
const SIZES = [
  { label: "Small (3 columns)", span: 3 },
  { label: "Medium (6 columns)", span: 6 },
  { label: "Wide (9 columns)", span: 9 },
  { label: "Full width", span: 12 },
];

function ResizeHandle({
  w,
  grid,
  onChange,
}: {
  w: WidgetInstance;
  grid: React.RefObject<HTMLDivElement | null>;
  onChange: (span: number, rows: number) => void;
}) {
  const start = useRef<{ x: number; y: number; span: number; rows: number } | null>(null);
  const clamp = (n: number, a: number, b: number) => Math.min(b, Math.max(a, n));
  return (
    <button
      type="button"
      aria-label={`Resize ${w.title ?? widgetDef(w.type)?.label}. Arrow keys change size.`}
      className="absolute bottom-1 right-1 hidden size-8 cursor-nwse-resize touch-none place-items-center rounded-sm text-muted-foreground hover:bg-muted lg:grid"
      onPointerDown={(e) => {
        e.preventDefault();
        e.currentTarget.setPointerCapture(e.pointerId);
        start.current = { x: e.clientX, y: e.clientY, span: w.span, rows: w.rows };
      }}
      onPointerMove={(e) => {
        const s = start.current;
        const el = grid.current;
        if (!s || !el) return;
        const colW = (el.clientWidth + GAP) / 12;
        onChange(
          clamp(s.span + Math.round((e.clientX - s.x) / colW), 2, 12),
          clamp(s.rows + Math.round((e.clientY - s.y) / (ROW + GAP)), 1, 6),
        );
      }}
      onPointerUp={() => {
        start.current = null;
      }}
      onKeyDown={(e) => {
        const d: Record<string, [number, number]> = {
          ArrowRight: [1, 0],
          ArrowLeft: [-1, 0],
          ArrowDown: [0, 1],
          ArrowUp: [0, -1],
        };
        const v = d[e.key];
        if (!v) return;
        e.preventDefault();
        onChange(clamp(w.span + v[0], 2, 12), clamp(w.rows + v[1], 1, 6));
      }}
    >
      <svg viewBox="0 0 12 12" className="size-3" aria-hidden>
        <path d="M11 5 5 11M11 8l-3 3" stroke="currentColor" strokeWidth="1.5" fill="none" />
      </svg>
    </button>
  );
}

function WidgetFrame({
  w,
  ctx,
  editing,
  grid,
  onResize,
  onConfigure,
  onDuplicate,
  onRemove,
}: {
  w: WidgetInstance;
  ctx: WidgetCtx;
  editing: boolean;
  grid: React.RefObject<HTMLDivElement | null>;
  onResize: (span: number, rows: number) => void;
  onConfigure: () => void;
  onDuplicate: () => void;
  onRemove: () => void;
}) {
  const def = widgetDef(w.type);
  const s = useSortable({ id: w.id, disabled: !editing });
  if (!def) return null;
  const md = w.span >= 6 ? 6 : 3;
  return (
    <div
      ref={s.setNodeRef}
      style={{
        transform: CSS.Transform.toString(s.transform),
        transition: s.transition,
        ["--span" as string]: Math.min(12, w.span),
        ["--md" as string]: md,
        ["--rows" as string]: w.rows,
      }}
      className={cn(
        "relative min-w-0 md:[grid-column:span_var(--md)] lg:[grid-column:span_var(--span)] lg:[grid-row:span_var(--rows)]",
        s.isDragging && "z-10 opacity-80",
        editing && "rounded-lg outline-2 outline-dashed outline-crust-line",
      )}
    >
      <Panel
        className="h-full"
        title={w.title ?? def.label}
        actions={
          editing ? (
            <button
              type="button"
              ref={s.setActivatorNodeRef}
              {...s.attributes}
              {...s.listeners}
              aria-label={`Drag ${def.label}`}
              className="grid size-10 cursor-grab touch-none place-items-center rounded-md hover:bg-muted active:cursor-grabbing md:size-8"
            >
              <GripVertical className="size-4" />
            </button>
          ) : (
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="ghost" size="icon" aria-label={`${def.label} options`}>
                  <MoreHorizontal />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                <DropdownMenuItem onSelect={onConfigure}>
                  <Settings2 /> Configure
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={onDuplicate}>
                  <Copy /> Duplicate
                </DropdownMenuItem>
                <DropdownMenuItem onSelect={onRemove} data-variant="destructive">
                  <Trash2 /> Remove
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          )
        }
        bodyClassName="min-h-[56px]"
      >
        <WidgetBody def={def} ctx={ctx} />
      </Panel>
      {editing ? <ResizeHandle w={w} grid={grid} onChange={onResize} /> : null}
    </div>
  );
}

export function DeviceDashboardPage() {
  const { id, device } = useCurrentDevice();
  const metrics = useDeviceMetrics(id);
  const history = useMetricHistory(id, "24h");
  const layoutQ = useLayout(id);
  const qc = useQueryClient();
  const saved = layoutQ.data;
  const EMPTY: Layout = { version: 1, widgets: [] };
  const [committed, setCommitted] = useState<Layout>(EMPTY);
  const [draft, setDraft] = useState<Layout>(EMPTY);
  const [revision, setRevision] = useState(0);
  const [editing, setEditing] = useState(false);
  const [custom, setCustom] = useState(false);
  const [addOpen, setAddOpen] = useState(false);
  const [cfg, setCfg] = useState<WidgetInstance | null>(null);
  const [confirm, setConfirm] = useState<"cancel" | "reset" | null>(null);
  const grid = useRef<HTMLDivElement>(null);
  const fileRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!saved) return;
    setCommitted(saved.layout);
    setDraft(saved.layout);
    setCustom(saved.custom);
    setRevision(saved.revision);
    setEditing(false);
  }, [saved]);
  const dirty = editing && JSON.stringify(draft) !== JSON.stringify(committed);
  useDirty("dashboard-edit", dirty);

  const sensors = useSensors(
    useSensor(PointerSensor, { activationConstraint: { distance: 6 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );
  const layout = editing ? draft : committed;

  if (!id || !device) return <DevicePage>{null}</DevicePage>;
  if (!saved)
    return (
      <DevicePage>
        {layoutQ.isError ? (
          <ErrorBanner
            title="Couldn't load the dashboard layout"
            message={layoutQ.error.message}
            onRetry={() => void layoutQ.refetch()}
          />
        ) : (
          <LoadingRows rows={4} />
        )}
      </DevicePage>
    );
  const defaultLayout = saved.default;
  const ctx: WidgetCtx = {
    device,
    telemetry: metrics.data?.telemetry,
    telemetryPending: metrics.isPending,
    history: history.data,
    historyPending: history.isPending,
  };

  const setWidgets = (fn: (w: WidgetInstance[]) => WidgetInstance[]) =>
    setDraft((d) => ({ ...d, widgets: fn(d.widgets) }));
  const onDragEnd = (e: DragEndEvent) => {
    if (!e.over || e.active.id === e.over.id) return;
    setWidgets((w) =>
      arrayMove(
        w,
        w.findIndex((x) => x.id === e.active.id),
        w.findIndex((x) => x.id === e.over!.id),
      ),
    );
  };
  const save = async () => {
    try {
      const r = await api.saveLayout(id, draft, revision);
      setCommitted(draft);
      setRevision(r.revision);
      setCustom(true);
      setEditing(false);
      void qc.invalidateQueries({ queryKey: ["layout", id] });
      toast.success("Dashboard layout saved on this device");
    } catch (e) {
      const err = e as api.ApiError;
      if (err.status === 409) {
        toast.error(err.message, {
          action: { label: "Reload", onClick: () => void qc.invalidateQueries({ queryKey: ["layout", id] }) },
        });
      } else toast.error(`Couldn't save the layout: ${err.message}`);
    }
  };
  const cancel = () => {
    if (dirty) setConfirm("cancel");
    else setEditing(false);
  };
  const resetNow = async () => {
    try {
      const r = await api.resetLayout(id);
      setDraft(r.layout);
      setCommitted(r.layout);
      setCustom(false);
      setRevision(0);
      setEditing(false);
      void qc.invalidateQueries({ queryKey: ["layout", id] });
      toast.success("Default layout restored");
    } catch (e) {
      toast.error(`Couldn't reset the layout: ${(e as Error).message}`);
    }
  };
  const exportLayout = async () => {
    const f = await api.exportLayout(id);
    const url = URL.createObjectURL(new Blob([JSON.stringify(f, null, 2)], { type: "application/json" }));
    const a = document.createElement("a");
    a.href = url;
    a.download = `${device.name}-layout.json`;
    a.click();
    URL.revokeObjectURL(url);
  };
  const importLayout = async (file: File) => {
    try {
      await api.importLayout(id, JSON.parse(await file.text()));
      void qc.invalidateQueries({ queryKey: ["layout", id] });
      toast.success("Layout imported");
    } catch (e) {
      toast.error(`Couldn't import: ${(e as Error).message}`);
    }
  };

  const actions = editing ? (
    <>
      <Button variant="outline" onClick={() => setAddOpen(true)}>
        <Plus /> Add widget
      </Button>
      <Button variant="ghost" onClick={() => setConfirm("reset")}>
        <RotateCcw /> Reset to default
      </Button>
      <Button variant="outline" onClick={cancel}>
        <X /> Cancel
      </Button>
      <Button onClick={() => void save()} disabled={!dirty}>
        <Save /> Save
      </Button>
    </>
  ) : (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="icon" aria-label="Layout import and export">
            <FileJson />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => void exportLayout()}>
            <Download /> Export layout
          </DropdownMenuItem>
          <DropdownMenuItem onSelect={() => fileRef.current?.click()}>
            <Upload /> Import layout…
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <Button
        variant="outline"
        onClick={() => {
          setDraft(committed);
          setEditing(true);
        }}
      >
        <Pencil /> Edit dashboard
      </Button>
    </>
  );

  return (
    <DevicePage wide actions={actions}>
      <input
        ref={fileRef}
        type="file"
        accept="application/json"
        className="sr-only"
        aria-label="Import layout file"
        onChange={(e) => {
          const f = e.target.files?.[0];
          if (f) void importLayout(f);
          e.target.value = "";
        }}
      />
      {layout.widgets.length === 0 ? (
        <EmptyState
          icon={<LayoutDashboard />}
          title="This dashboard is empty"
          description="Add a widget, or start from the default layout."
          action={
            <div className="flex gap-2">
              <Button
                onClick={() => {
                  setDraft(committed);
                  setEditing(true);
                  setAddOpen(true);
                }}
              >
                <Plus /> Add widget
              </Button>
              <Button variant="outline" onClick={() => void resetNow()}>
                Use default layout
              </Button>
            </div>
          }
        />
      ) : (
        <DndContext sensors={sensors} collisionDetection={closestCenter} onDragEnd={onDragEnd}>
          <SortableContext items={layout.widgets.map((w) => w.id)} strategy={rectSortingStrategy}>
            <div
              ref={grid}
              className="grid grid-cols-1 gap-4 md:grid-cols-6 lg:auto-rows-[140px] lg:grid-cols-12"
            >
              {layout.widgets.map((w) => (
                <WidgetFrame
                  key={w.id}
                  w={w}
                  ctx={ctx}
                  editing={editing}
                  grid={grid}
                  onResize={(span, rows) =>
                    setWidgets((a) => a.map((x) => (x.id === w.id ? { ...x, span, rows } : x)))
                  }
                  onConfigure={() => {
                    setDraft(committed);
                    setEditing(true);
                    setCfg(w);
                  }}
                  onDuplicate={() => {
                    setDraft({
                      ...committed,
                      widgets: committed.widgets.flatMap((x) =>
                        x.id === w.id ? [x, { ...x, id: newId() }] : [x],
                      ),
                    });
                    setEditing(true);
                  }}
                  onRemove={() => {
                    setDraft({ ...committed, widgets: committed.widgets.filter((x) => x.id !== w.id) });
                    setEditing(true);
                  }}
                />
              ))}
            </div>
          </SortableContext>
        </DndContext>
      )}
      {custom && !editing ? (
        <p className="text-xs text-muted-foreground">Using a customised layout.</p>
      ) : null}

      <Sheet open={addOpen} onOpenChange={setAddOpen}>
        <SheetContent>
          <SheetHeader>
            <SheetTitle>Add widget</SheetTitle>
            <SheetDescription>Choose from the built-in catalog.</SheetDescription>
          </SheetHeader>
          <ul className="flex flex-col gap-2 px-5 pb-5">
            {CATALOG.map((c) => (
              <li key={c.type}>
                <button
                  type="button"
                  className="flex min-h-14 w-full items-center gap-3 rounded-lg border p-3 text-left hover:bg-muted/50"
                  onClick={() => {
                    setWidgets((w) => [...w, { id: newId(), type: c.type, span: c.span, rows: c.rows }]);
                    setAddOpen(false);
                  }}
                >
                  <span className="grid size-10 shrink-0 place-items-center rounded-md bg-accent text-primary">
                    <c.icon className="size-5" />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block font-semibold">{c.label}</span>
                    <span className="block text-xs text-muted-foreground">{c.description}</span>
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </SheetContent>
      </Sheet>

      <Sheet
        open={!!cfg}
        onOpenChange={(o) => {
          if (!o) setCfg(null);
        }}
      >
        <SheetContent>
          {cfg ? (
            <>
              <SheetHeader>
                <SheetTitle>Configure widget</SheetTitle>
                <SheetDescription>Widgets hold no code, only a title and size.</SheetDescription>
              </SheetHeader>
              <div className="flex flex-col gap-4 px-5">
                <div className="grid gap-1.5">
                  <Label htmlFor="w-title">Title</Label>
                  <Input
                    id="w-title"
                    value={cfg.title ?? ""}
                    placeholder={widgetDef(cfg.type)?.label}
                    onChange={(e) => setCfg({ ...cfg, title: e.target.value || undefined })}
                  />
                </div>
                <div className="grid gap-1.5">
                  <Label>Width</Label>
                  <Select
                    value={String(SIZES.some((s) => s.span === cfg.span) ? cfg.span : 6)}
                    onValueChange={(v) => setCfg({ ...cfg, span: Number(v) })}
                  >
                    <SelectTrigger>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {SIZES.map((s) => (
                        <SelectItem key={s.span} value={String(s.span)}>
                          {s.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <SheetFooter>
                <Button variant="outline" onClick={() => setCfg(null)}>
                  Cancel
                </Button>
                <Button
                  onClick={() => {
                    setWidgets((a) => a.map((x) => (x.id === cfg.id ? cfg : x)));
                    setCfg(null);
                  }}
                >
                  Apply
                </Button>
              </SheetFooter>
            </>
          ) : null}
        </SheetContent>
      </Sheet>

      <AlertDialog
        open={confirm !== null}
        onOpenChange={(o) => {
          if (!o) setConfirm(null);
        }}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>
              {confirm === "reset" ? "Reset to the default layout?" : "Discard your changes?"}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {confirm === "reset"
                ? "Your customised layout for this device is replaced by the default."
                : "Edits to this dashboard haven't been saved."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep editing</AlertDialogCancel>
            <AlertDialogAction
              variant="destructive"
              onClick={() => {
                if (confirm === "reset") void resetNow();
                else {
                  setDraft(committed);
                  setEditing(false);
                }
                setConfirm(null);
              }}
            >
              {confirm === "reset" ? "Reset" : "Discard"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </DevicePage>
  );
}

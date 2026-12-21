import { useMemo } from "react";
import { useSearchParams } from "react-router";
import {
  flexRender,
  getCoreRowModel,
  getPaginationRowModel,
  getSortedRowModel,
  useReactTable,
  type ColumnDef,
  type SortingState,
} from "@tanstack/react-table";
import {
  ArrowDown,
  ArrowUp,
  ChevronLeft,
  ChevronRight,
  MoreHorizontal,
  RefreshCw,
  Search,
  X,
} from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";
import { EmptyState } from "@/components/kana/page";
import { cn } from "@/lib/utils";

export type TableFilter<T> = {
  key: string;
  label: string;
  options: { value: string; label: string }[];
  match: (row: T, value: string) => boolean;
};
export type RowAction = {
  label: string;
  onSelect: () => void;
  destructive?: boolean;
};
export const PAGE_SIZES = [10, 20, 50, 100] as const;

type Props<T> = {
  columns: ColumnDef<T, unknown>[];
  data: T[];
  getRowId: (row: T) => string;
  /** Text searched by the search box. */
  searchText?: (row: T) => string;
  searchPlaceholder?: string;
  filters?: TableFilter<T>[];
  /** Adds "View" as the first item of the row's actions menu. Rows never open on click. */
  onView?: (row: T) => void;
  /** Further items for the row's actions menu, after "View". */
  rowActions?: (row: T) => RowAction[];
  /** Name of a row, for the menu button's accessible label. */
  rowLabel?: (row: T) => string;
  /** Mobile (<768px) rendering of one row as a card. */
  renderCard: (row: T) => React.ReactNode;
  onRefresh?: () => void;
  refreshing?: boolean;
  empty?: { title: string; description?: string };
  label: string;
};

export function DataTable<T>({
  columns,
  data,
  getRowId,
  searchText,
  searchPlaceholder = "Search…",
  filters = [],
  onView,
  rowActions,
  rowLabel,
  renderCard,
  onRefresh,
  refreshing,
  empty,
  label,
}: Props<T>) {
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const size = PAGE_SIZES.find((s) => s === Number(params.get("size"))) ?? 20;
  const pageIndex = Math.max(0, Number(params.get("page") ?? 1) - 1) || 0;
  const sortParam = params.get("sort");
  const sorting: SortingState = sortParam
    ? [{ id: sortParam.replace(/^-/, ""), desc: sortParam.startsWith("-") }]
    : [];

  const update = (changes: Record<string, string | null>, resetPage = true) =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        for (const [k, v] of Object.entries(changes)) {
          if (v) next.set(k, v);
          else next.delete(k);
        }
        if (resetPage) next.delete("page");
        return next;
      },
      { replace: true },
    );

  const filtered = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return data.filter((row) => {
      if (needle && searchText && !searchText(row).toLowerCase().includes(needle)) return false;
      return filters.every((f) => {
        const v = params.get(f.key);
        return !v || v === "all" || f.match(row, v);
      });
    });
  }, [data, q, searchText, filters, params]);

  const table = useReactTable({
    data: filtered,
    columns,
    getRowId,
    state: { sorting, pagination: { pageIndex, pageSize: size } },
    onSortingChange: (u) => {
      const next = typeof u === "function" ? u(sorting) : u;
      update({ sort: next[0] ? `${next[0].desc ? "-" : ""}${next[0].id}` : null }, false);
    },
    getCoreRowModel: getCoreRowModel(),
    getSortedRowModel: getSortedRowModel(),
    getPaginationRowModel: getPaginationRowModel(),
    autoResetPageIndex: false,
  });

  const actionsOf = (row: T) => [
    ...(onView ? [{ label: "View", onSelect: () => onView(row) }] : []),
    ...(rowActions?.(row) ?? []),
  ];
  const hasMenu = !!onView || !!rowActions;
  const menu = (row: T) => {
    const items = actionsOf(row);
    if (items.length === 0) return null;
    return (
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="ghost" size="icon" aria-label={`${rowLabel?.(row) ?? "Row"} actions`}>
            <MoreHorizontal />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {items.map((a) => (
            <DropdownMenuItem
              key={a.label}
              data-variant={a.destructive ? "destructive" : undefined}
              onSelect={a.onSelect}
            >
              {a.label}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
    );
  };

  const total = filtered.length;
  const pages = Math.max(1, Math.ceil(total / size));
  const safePage = Math.min(pageIndex, pages - 1);
  const from = total === 0 ? 0 : safePage * size + 1;
  const to = Math.min(total, (safePage + 1) * size);
  const rows = table.getRowModel().rows;
  const hasFilters = !!q || filters.some((f) => params.get(f.key) && params.get(f.key) !== "all");
  const clear = () => update({ q: null, ...Object.fromEntries(filters.map((f) => [f.key, null])) });

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center gap-2" role="search" aria-label={`${label} filters`}>
        {searchText ? (
          <div className="relative min-w-[180px] flex-1 sm:max-w-xs">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
              aria-hidden
            />
            <Input
              aria-label={`Search ${label}`}
              placeholder={searchPlaceholder}
              value={q}
              onChange={(e) => update({ q: e.target.value || null })}
              className="pl-8"
            />
          </div>
        ) : null}
        {filters.map((f) => (
          <Select
            key={f.key}
            value={params.get(f.key) ?? "all"}
            onValueChange={(v) => update({ [f.key]: v === "all" ? null : v })}
          >
            <SelectTrigger aria-label={f.label} className="w-auto min-w-[130px]">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="all">{f.label}: all</SelectItem>
              {f.options.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ))}
        {hasFilters ? (
          <Button variant="ghost" size="sm" onClick={clear}>
            <X /> Clear all filters
          </Button>
        ) : null}
        {onRefresh ? (
          <Button
            variant="outline"
            size="sm"
            className="ml-auto"
            onClick={onRefresh}
            aria-label={`Refresh ${label}`}
          >
            <RefreshCw className={cn(refreshing && "animate-spin")} /> Refresh
          </Button>
        ) : null}
      </div>

      {total === 0 ? (
        <EmptyState
          title={hasFilters ? "No records match these filters" : (empty?.title ?? "Nothing here yet")}
          description={hasFilters ? "Try clearing a filter." : empty?.description}
          action={
            hasFilters ? (
              <Button variant="outline" size="sm" onClick={clear}>
                Clear all filters
              </Button>
            ) : undefined
          }
        />
      ) : (
        <>
          <div className="hidden overflow-hidden rounded-lg border md:block">
            <Table aria-label={label}>
              <TableHeader>
                {table.getHeaderGroups().map((hg) => (
                  <tr key={hg.id}>
                    {hg.headers.map((h) => {
                      const dir = h.column.getIsSorted();
                      return (
                        <TableHead
                          key={h.id}
                          aria-sort={dir === "asc" ? "ascending" : dir === "desc" ? "descending" : undefined}
                        >
                          {h.column.getCanSort() ? (
                            <button
                              type="button"
                              className="eyebrow inline-flex items-center gap-1 hover:text-foreground"
                              onClick={h.column.getToggleSortingHandler()}
                            >
                              {flexRender(h.column.columnDef.header, h.getContext())}
                              {dir === "asc" ? (
                                <ArrowUp className="size-3" />
                              ) : dir === "desc" ? (
                                <ArrowDown className="size-3" />
                              ) : null}
                            </button>
                          ) : (
                            flexRender(h.column.columnDef.header, h.getContext())
                          )}
                        </TableHead>
                      );
                    })}
                    {hasMenu ? <TableHead className="w-12" aria-label="Actions" /> : null}
                  </tr>
                ))}
              </TableHeader>
              <TableBody>
                {rows.map((row) => (
                  <TableRow key={row.id}>
                    {row.getVisibleCells().map((c) => (
                      <TableCell key={c.id}>{flexRender(c.column.columnDef.cell, c.getContext())}</TableCell>
                    ))}
                    {hasMenu ? <TableCell className="w-12 text-right">{menu(row.original)}</TableCell> : null}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
          <ul className="flex flex-col gap-3 md:hidden" aria-label={label}>
            {rows.map((row) => (
              <li key={row.id}>
                <div className="flex items-start gap-2 rounded-lg border bg-card p-4">
                  <div className="min-w-0 flex-1">{renderCard(row.original)}</div>
                  {hasMenu ? <div className="-my-1.5 -mr-2 shrink-0">{menu(row.original)}</div> : null}
                </div>
              </li>
            ))}
          </ul>
        </>
      )}

      <div className="flex flex-wrap items-center justify-between gap-3 text-[13px] text-muted-foreground">
        <span className="figures">
          Showing {from}–{to} of {total} records
        </span>
        <div className="flex items-center gap-2">
          <Select value={String(size)} onValueChange={(v) => update({ size: v === "20" ? null : v })}>
            <SelectTrigger aria-label="Rows per page" className="w-auto">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {PAGE_SIZES.map((s) => (
                <SelectItem key={s} value={String(s)}>
                  {s} / page
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Button
            variant="outline"
            size="icon"
            aria-label="Previous page"
            disabled={safePage === 0}
            onClick={() => update({ page: safePage > 1 ? String(safePage) : null }, false)}
          >
            <ChevronLeft />
          </Button>
          <Button
            variant="outline"
            size="icon"
            aria-label="Next page"
            disabled={safePage >= pages - 1}
            onClick={() => update({ page: String(safePage + 2) }, false)}
          >
            <ChevronRight />
          </Button>
        </div>
      </div>
    </div>
  );
}

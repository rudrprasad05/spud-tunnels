import { RelTime } from "@/components/kana/time";
import { useNow } from "@/hooks/use-now";
import { POLL_MS } from "@/lib/queries";
import { cn } from "@/lib/utils";

/** "Updated 12 sec ago", turning into a warning "Stale · 4 min" when old or failed (UI-008). */
export function DataAge({
  updatedAt,
  stale,
  className,
}: {
  updatedAt: number | string | null | undefined;
  stale?: boolean;
  className?: string;
}) {
  const now = useNow(10_000);
  const t =
    updatedAt == null ? null : typeof updatedAt === "number" ? updatedAt : new Date(updatedAt).getTime();
  const old = t != null && t > 0 && now - t > POLL_MS * 2.5;
  const isStale = stale || old;
  if (!t) return null;
  return (
    <span
      className={cn(
        "whitespace-nowrap text-[11px]",
        isStale ? "font-bold text-warning" : "text-muted-foreground",
        className,
      )}
    >
      {isStale ? "Stale · " : "Updated "}
      <RelTime value={t} />
    </span>
  );
}

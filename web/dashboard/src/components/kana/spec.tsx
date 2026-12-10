import { cn } from "@/lib/utils";

/** Key/value lines joined by a dotted leader: Kernel ······ 6.18.8 */
export function SpecList({ items, className }: { items: [string, React.ReactNode][]; className?: string }) {
  return (
    <dl className={cn("flex flex-col gap-2 text-[13px]", className)}>
      {items.map(([k, v]) => (
        <div key={k} className="leader">
          <dt className="text-muted-foreground">{k}</dt>
          <dd className="figures min-w-0 break-words text-right">{v ?? "—"}</dd>
        </div>
      ))}
    </dl>
  );
}

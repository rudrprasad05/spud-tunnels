import { initialsOf } from "@/lib/format";
import { cn } from "@/lib/utils";

export function Initials({ name, dark, className }: { name: string; dark?: boolean; className?: string }) {
  return (
    <span
      aria-hidden
      className={cn(
        "grid size-8 shrink-0 place-items-center rounded-md text-[11px] font-bold",
        dark ? "bg-foreground text-background" : "bg-accent text-accent-foreground",
        className,
      )}
    >
      {initialsOf(name)}
    </span>
  );
}

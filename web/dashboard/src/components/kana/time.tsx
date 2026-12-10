import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover";
import { useNow } from "@/hooks/use-now";
import { absoluteTime, relativeAge } from "@/lib/format";
import { cn } from "@/lib/utils";

/** Relative age; hover (title) or tap/Enter (popover) shows the absolute time. */
export function RelTime({
  value,
  className,
  prefix,
}: {
  value: string | number | Date | null | undefined;
  className?: string;
  prefix?: string;
}) {
  const now = useNow();
  const abs = absoluteTime(value);
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          title={abs}
          className={cn(
            "cursor-help rounded-sm underline decoration-dotted decoration-muted-foreground/60 underline-offset-2",
            className,
          )}
        >
          {prefix}
          {relativeAge(value, now)}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-auto px-3 py-2 text-xs">
        <span className="figures">{abs}</span>
      </PopoverContent>
    </Popover>
  );
}

import { Popover as P } from "radix-ui";
import { cn } from "@/lib/utils";

export const Popover = P.Root;
export const PopoverTrigger = P.Trigger;
export const PopoverAnchor = P.Anchor;
export function PopoverContent({
  className,
  align = "start",
  sideOffset = 6,
  ...p
}: React.ComponentProps<typeof P.Content>) {
  return (
    <P.Portal>
      <P.Content
        align={align}
        sideOffset={sideOffset}
        className={cn(
          "z-50 w-72 max-w-[calc(100vw-24px)] rounded-lg border bg-popover p-0 text-popover-foreground shadow-lg",
          className,
        )}
        {...p}
      />
    </P.Portal>
  );
}

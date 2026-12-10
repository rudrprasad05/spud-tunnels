import { DropdownMenu as M } from "radix-ui";
import { cn } from "@/lib/utils";

export const DropdownMenu = M.Root;
export const DropdownMenuTrigger = M.Trigger;
export function DropdownMenuContent({
  className,
  align = "end",
  sideOffset = 6,
  ...p
}: React.ComponentProps<typeof M.Content>) {
  return (
    <M.Portal>
      <M.Content
        align={align}
        sideOffset={sideOffset}
        className={cn("z-50 min-w-48 rounded-lg border bg-popover p-1 shadow-lg", className)}
        {...p}
      />
    </M.Portal>
  );
}
export const DropdownMenuItem = ({ className, ...p }: React.ComponentProps<typeof M.Item>) => (
  <M.Item
    className={cn(
      "flex min-h-10 cursor-default select-none items-center gap-2 rounded-md px-2.5 text-[13px] outline-none data-[highlighted]:bg-muted data-[disabled]:opacity-50 data-[variant=destructive]:text-destructive md:min-h-8 [&_svg]:size-4",
      className,
    )}
    {...p}
  />
);
export const DropdownMenuLabel = ({ className, ...p }: React.ComponentProps<typeof M.Label>) => (
  <M.Label className={cn("eyebrow px-2.5 py-1.5 text-muted-foreground", className)} {...p} />
);
export const DropdownMenuSeparator = ({ className, ...p }: React.ComponentProps<typeof M.Separator>) => (
  <M.Separator className={cn("my-1 h-px bg-border", className)} {...p} />
);

import { Command as C } from "cmdk";
import { Search } from "lucide-react";
import { cn } from "@/lib/utils";

export const Command = ({ className, ...p }: React.ComponentProps<typeof C>) => (
  <C
    className={cn(
      "flex w-full flex-col overflow-hidden rounded-lg bg-popover text-popover-foreground",
      className,
    )}
    {...p}
  />
);
export function CommandInput({ className, ...p }: React.ComponentProps<typeof C.Input>) {
  return (
    <div className="flex items-center gap-2 border-b px-3">
      <Search className="size-4 shrink-0 text-muted-foreground" />
      <C.Input
        className={cn(
          "h-11 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground",
          className,
        )}
        {...p}
      />
    </div>
  );
}
export const CommandList = ({ className, ...p }: React.ComponentProps<typeof C.List>) => (
  <C.List className={cn("max-h-[320px] overflow-y-auto p-1", className)} {...p} />
);
export const CommandEmpty = (p: React.ComponentProps<typeof C.Empty>) => (
  <C.Empty className="px-3 py-6 text-center text-[13px] text-muted-foreground" {...p} />
);
export const CommandGroup = ({ className, ...p }: React.ComponentProps<typeof C.Group>) => (
  <C.Group
    className={cn(
      "[&_[cmdk-group-heading]]:eyebrow [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:py-1.5 [&_[cmdk-group-heading]]:text-muted-foreground",
      className,
    )}
    {...p}
  />
);
export const CommandItem = ({ className, ...p }: React.ComponentProps<typeof C.Item>) => (
  <C.Item
    className={cn(
      "flex min-h-10 cursor-default select-none items-center gap-2 rounded-md px-2 text-[13px] data-[selected=true]:bg-muted [&_svg]:size-4",
      className,
    )}
    {...p}
  />
);

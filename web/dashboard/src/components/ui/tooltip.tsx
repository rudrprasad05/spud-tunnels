import { Tooltip as T } from "radix-ui";
import { cn } from "@/lib/utils";

export const TooltipProvider = ({ children }: { children: React.ReactNode }) => (
  <T.Provider delayDuration={150}>{children}</T.Provider>
);
export const Tooltip = T.Root;
export const TooltipTrigger = T.Trigger;
export function TooltipContent({ className, sideOffset = 6, ...p }: React.ComponentProps<typeof T.Content>) {
  return (
    <T.Portal>
      <T.Content
        sideOffset={sideOffset}
        className={cn(
          "z-[70] max-w-xs rounded-md bg-foreground px-2.5 py-1.5 text-xs text-background",
          className,
        )}
        {...p}
      />
    </T.Portal>
  );
}

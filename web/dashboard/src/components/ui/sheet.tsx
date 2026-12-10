import { Dialog as D } from "radix-ui";
import { X } from "lucide-react";
import { cn } from "@/lib/utils";

export const Sheet = D.Root;
export const SheetTrigger = D.Trigger;
export const SheetClose = D.Close;

export function SheetContent({
  className,
  side = "right",
  children,
  ...p
}: React.ComponentProps<typeof D.Content> & { side?: "right" | "left" | "bottom" }) {
  const sides = {
    right: "inset-y-0 right-0 w-full max-w-md border-l",
    left: "inset-y-0 left-0 w-[280px] max-w-[85vw] border-r",
    bottom: "inset-x-0 bottom-0 max-h-[85vh] rounded-t-2xl border-t",
  };
  return (
    <D.Portal>
      <D.Overlay className="fixed inset-0 z-50 bg-foreground/40" />
      <D.Content
        className={cn(
          "fixed z-50 flex flex-col gap-4 overflow-y-auto bg-card shadow-xl",
          sides[side],
          className,
        )}
        {...p}
      >
        {children}
        <D.Close
          aria-label="Close"
          className="absolute right-3 top-3 grid size-10 place-items-center rounded-md text-muted-foreground hover:bg-muted"
        >
          <X className="size-4" />
        </D.Close>
      </D.Content>
    </D.Portal>
  );
}
export const SheetHeader = ({ className, ...p }: React.ComponentProps<"div">) => (
  <div className={cn("flex flex-col gap-1 px-5 pt-5 pr-14", className)} {...p} />
);
export const SheetFooter = ({ className, ...p }: React.ComponentProps<"div">) => (
  <div className={cn("mt-auto flex flex-wrap justify-end gap-2 border-t px-5 py-4", className)} {...p} />
);
export const SheetTitle = ({ className, ...p }: React.ComponentProps<typeof D.Title>) => (
  <D.Title className={cn("font-display text-lg font-semibold", className)} {...p} />
);
export const SheetDescription = ({ className, ...p }: React.ComponentProps<typeof D.Description>) => (
  <D.Description className={cn("text-[13px] text-muted-foreground", className)} {...p} />
);

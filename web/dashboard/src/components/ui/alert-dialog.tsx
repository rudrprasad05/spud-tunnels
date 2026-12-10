import { AlertDialog as A } from "radix-ui";
import { cn } from "@/lib/utils";
import { buttonVariants } from "./button";

export const AlertDialog = A.Root;
export const AlertDialogTrigger = A.Trigger;
export function AlertDialogContent({ className, ...p }: React.ComponentProps<typeof A.Content>) {
  return (
    <A.Portal>
      <A.Overlay className="fixed inset-0 z-50 bg-foreground/40" />
      <A.Content
        className={cn(
          "fixed left-1/2 top-1/2 z-50 grid w-[calc(100vw-32px)] max-w-md -translate-x-1/2 -translate-y-1/2 gap-4 rounded-lg border bg-card p-5 shadow-xl",
          className,
        )}
        {...p}
      />
    </A.Portal>
  );
}
export const AlertDialogHeader = ({ className, ...p }: React.ComponentProps<"div">) => (
  <div className={cn("flex flex-col gap-1", className)} {...p} />
);
export const AlertDialogFooter = ({ className, ...p }: React.ComponentProps<"div">) => (
  <div className={cn("flex flex-wrap justify-end gap-2", className)} {...p} />
);
export const AlertDialogTitle = ({ className, ...p }: React.ComponentProps<typeof A.Title>) => (
  <A.Title className={cn("font-display text-lg font-semibold", className)} {...p} />
);
export const AlertDialogDescription = ({ className, ...p }: React.ComponentProps<typeof A.Description>) => (
  <A.Description className={cn("text-[13px] text-muted-foreground", className)} {...p} />
);
export const AlertDialogCancel = ({ className, ...p }: React.ComponentProps<typeof A.Cancel>) => (
  <A.Cancel className={cn(buttonVariants({ variant: "outline" }), className)} {...p} />
);
export const AlertDialogAction = ({
  className,
  variant,
  ...p
}: React.ComponentProps<typeof A.Action> & { variant?: "default" | "destructive" }) => (
  <A.Action className={cn(buttonVariants({ variant: variant ?? "default" }), className)} {...p} />
);

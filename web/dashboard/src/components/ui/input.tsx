import * as React from "react";
import { cn } from "@/lib/utils";

export function Input({ className, type, ...p }: React.ComponentProps<"input">) {
  return (
    <input
      type={type}
      className={cn(
        "h-10 w-full min-w-0 rounded-md border border-input bg-card px-3 text-sm placeholder:text-muted-foreground disabled:opacity-50 md:h-9",
        "aria-invalid:border-destructive",
        className,
      )}
      {...p}
    />
  );
}
export const Label = ({ className, ...p }: React.ComponentProps<"label">) => (
  <label className={cn("text-[13px] font-medium", className)} {...p} />
);

import { cn } from "@/lib/utils";
export const Separator = ({ className, ...p }: React.ComponentProps<"div">) => (
  <div role="separator" className={cn("h-px w-full bg-border", className)} {...p} />
);

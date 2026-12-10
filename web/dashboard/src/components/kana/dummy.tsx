import { FlaskConical } from "lucide-react";
import { cn } from "@/lib/utils";

export function DummyBanner({ className, children }: { className?: string; children?: React.ReactNode }) {
  return (
    <div
      role="note"
      className={cn(
        "flex items-center gap-2 rounded-md border border-dashed border-crust-line bg-crust/40 px-3 py-2 text-xs font-bold text-muted-foreground",
        className,
      )}
    >
      <FlaskConical className="size-3.5 shrink-0" aria-hidden />
      <span>
        Sample data — not connected yet{children ? <span className="font-medium"> · {children}</span> : null}
      </span>
    </div>
  );
}
/** Wraps fixture-fed content in a dashed zone with the banner. */
export function DummyZone({
  children,
  className,
  note,
}: {
  children: React.ReactNode;
  className?: string;
  note?: string;
}) {
  return (
    <div
      className={cn("flex flex-col gap-3 rounded-lg border border-dashed border-crust-line p-3", className)}
    >
      <DummyBanner>{note}</DummyBanner>
      {children}
    </div>
  );
}

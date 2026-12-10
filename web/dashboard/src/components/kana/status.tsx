import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";
import type { StatusInfo, Tone } from "@/lib/status";

const dotColor: Record<Tone, string> = {
  success: "bg-success",
  warning: "bg-warning",
  destructive: "bg-destructive",
  accent: "bg-primary",
  muted: "bg-muted-foreground/50",
  outline: "hidden",
};
export function StatusDot({
  status,
  className,
}: {
  status: Pick<StatusInfo, "tone" | "pulse" | "outlineDot">;
  className?: string;
}) {
  return (
    <span
      aria-hidden
      className={cn(
        "inline-block size-2 shrink-0 rounded-full",
        dotColor[status.tone],
        status.pulse && "pulse-dot",
        status.outlineDot && "border-2 border-warning bg-transparent",
        className,
      )}
    />
  );
}
const variantOf: Record<Tone, "success" | "warning" | "destructive" | "default" | "muted" | "outline"> = {
  success: "success",
  warning: "warning",
  destructive: "destructive",
  accent: "default",
  muted: "muted",
  outline: "outline",
};
/** Text is always present: status is never conveyed by colour alone. */
export function StatusBadge({ status, className }: { status: StatusInfo; className?: string }) {
  return (
    <Badge variant={variantOf[status.tone]} className={className}>
      <StatusDot status={status} />
      {status.label}
    </Badge>
  );
}
export function ToneBadge({ tone, children }: { tone: Tone; children: React.ReactNode }) {
  return <Badge variant={variantOf[tone]}>{children}</Badge>;
}

import { cn } from "@/lib/utils";

/** Plate-mark construction (placeholder until the final mark exists): a spud outline with an inner dot. */
export function BrandMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 32 32" aria-hidden className={cn("size-7 text-primary", className)} fill="none">
      <path
        d="M16 3.5c6.2 0 11.5 4.1 11.5 10.6 0 7.6-5.6 14.4-12.2 14.4C8.7 28.5 4.5 23.7 4.5 17.4 4.5 9.4 9.7 3.5 16 3.5Z"
        stroke="currentColor"
        strokeWidth="2"
      />
      <circle cx="16" cy="16" r="3.2" fill="currentColor" />
    </svg>
  );
}
export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn("font-display text-[22px] font-semibold leading-none tracking-tight", className)}>
      spudshell
    </span>
  );
}
export function Brand({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex items-center gap-2", className)}>
      <BrandMark />
      <Wordmark />
    </span>
  );
}

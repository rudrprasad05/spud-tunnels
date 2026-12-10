import { Select as S } from "radix-ui";
import { Check, ChevronDown } from "lucide-react";
import { cn } from "@/lib/utils";

export const Select = S.Root;
export const SelectValue = S.Value;
export function SelectTrigger({ className, children, ...p }: React.ComponentProps<typeof S.Trigger>) {
  return (
    <S.Trigger
      className={cn(
        "flex h-10 w-full items-center justify-between gap-2 rounded-md border border-input bg-card px-3 text-sm md:h-9",
        className,
      )}
      {...p}
    >
      {children}
      <S.Icon>
        <ChevronDown className="size-4 text-muted-foreground" />
      </S.Icon>
    </S.Trigger>
  );
}
export function SelectContent({ className, children, ...p }: React.ComponentProps<typeof S.Content>) {
  return (
    <S.Portal>
      <S.Content
        position="popper"
        sideOffset={4}
        className={cn(
          "z-[60] min-w-[var(--radix-select-trigger-width)] rounded-lg border bg-popover p-1 shadow-lg",
          className,
        )}
        {...p}
      >
        <S.Viewport>{children}</S.Viewport>
      </S.Content>
    </S.Portal>
  );
}
export function SelectItem({ className, children, ...p }: React.ComponentProps<typeof S.Item>) {
  return (
    <S.Item
      className={cn(
        "relative flex min-h-10 cursor-default select-none items-center rounded-md pl-8 pr-2 text-[13px] outline-none data-[highlighted]:bg-muted md:min-h-8",
        className,
      )}
      {...p}
    >
      <S.ItemIndicator className="absolute left-2">
        <Check className="size-4" />
      </S.ItemIndicator>
      <S.ItemText>{children}</S.ItemText>
    </S.Item>
  );
}

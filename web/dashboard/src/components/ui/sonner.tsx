import { Toaster as S } from "sonner";
export const Toaster = () => (
  <S
    position="bottom-right"
    richColors={false}
    toastOptions={{
      classNames: { toast: "!bg-card !text-foreground !border-border !rounded-lg !font-sans" },
    }}
  />
);

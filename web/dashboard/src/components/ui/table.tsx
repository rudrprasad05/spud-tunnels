import { cn } from "@/lib/utils";

export const Table = ({ className, ...p }: React.ComponentProps<"table">) => (
  <div className="w-full overflow-x-auto">
    <table className={cn("w-full caption-bottom text-[13px]", className)} {...p} />
  </div>
);
export const TableHeader = ({ className, ...p }: React.ComponentProps<"thead">) => (
  <thead className={cn("[&_tr]:border-b", className)} {...p} />
);
export const TableBody = (p: React.ComponentProps<"tbody">) => <tbody {...p} />;
export const TableRow = ({ className, ...p }: React.ComponentProps<"tr">) => (
  <tr
    className={cn(
      "border-b last:border-0 data-[clickable=true]:cursor-pointer data-[clickable=true]:hover:bg-muted/50",
      className,
    )}
    {...p}
  />
);
export const TableHead = ({ className, ...p }: React.ComponentProps<"th">) => (
  <th className={cn("eyebrow h-10 px-3 text-left align-middle text-muted-foreground", className)} {...p} />
);
export const TableCell = ({ className, ...p }: React.ComponentProps<"td">) => (
  <td className={cn("px-3 py-2.5 align-middle", className)} {...p} />
);

import { useNavigate } from "react-router";
import { ChevronsUpDown, LogOut, ShieldCheck } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Initials } from "@/components/kana/initials";
import { useAuth } from "@/lib/auth";
import { signOut } from "@/lib/auth";

export function AccountMenu() {
  const hub = useAuth().info?.deviceName ?? "this device";
  const nav = useNavigate();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <button
          type="button"
          aria-label="Account menu"
          className="flex min-h-12 w-full items-center gap-2.5 rounded-lg p-2 text-left hover:bg-muted"
        >
          <Initials name="Owner" className="rounded-full" />
          <span className="min-w-0 flex-1">
            <span className="block text-[13px] font-semibold leading-4">Owner</span>
            <span className="block truncate text-[11px] leading-4 text-muted-foreground">via {hub}</span>
          </span>
          <ChevronsUpDown className="size-4 text-muted-foreground" aria-hidden />
        </button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" side="top" className="w-56">
        <DropdownMenuItem onSelect={() => nav("/fleet/settings?tab=security")}>
          <ShieldCheck /> Security
        </DropdownMenuItem>
        <DropdownMenuItem
          onSelect={() => {
            void signOut();
            nav("/login");
          }}
        >
          <LogOut /> Sign out
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

import { NavLink } from "react-router";
import { LayoutGrid } from "lucide-react";
import { Brand } from "@/components/kana/brand";
import { DeviceSwitcher } from "@/components/shell/device-switcher";
import { AccountMenu } from "@/components/shell/account-menu";
import { useDeviceId } from "@/hooks/use-device";
import { useDevices } from "@/lib/queries";
import { DEVICE_GROUPS, DEVICE_PAGES, FLEET_PAGES, devicePath, getLastDevice } from "@/lib/nav";
import { cn } from "@/lib/utils";

const item = ({ isActive }: { isActive: boolean }) =>
  cn(
    "relative flex h-10 items-center gap-2.5 rounded-md px-3 text-[13px] font-medium md:h-9",
    isActive ? "bg-accent text-accent-foreground [&_svg]:text-primary" : "text-foreground/80 hover:bg-muted",
  );
const Bar = ({ active }: { active: boolean }) =>
  active ? <span aria-hidden className="absolute inset-y-1.5 left-0 w-[3px] rounded-r bg-primary" /> : null;

export function SidebarContent({ onNavigate }: { onNavigate?: () => void }) {
  const id = useDeviceId();
  const devices = useDevices();
  const fallback =
    id ?? (devices.data?.some((d) => d.id === getLastDevice()) ? getLastDevice() : devices.data?.[0]?.id);
  return (
    <div className="flex h-full flex-col gap-4 p-3">
      <div className="px-1 pt-1">
        <Brand />
      </div>
      <DeviceSwitcher onNavigate={onNavigate} />
      <nav aria-label="Primary" className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto">
        <div className="flex flex-col gap-0.5">
          <div className="eyebrow px-3 pb-1 text-muted-foreground">Overview</div>
          <NavLink to="/" end onClick={onNavigate} className={item}>
            {({ isActive }) => (
              <>
                <Bar active={isActive} />
                <LayoutGrid className="size-4" aria-hidden />
                Fleet overview
              </>
            )}
          </NavLink>
        </div>
        {DEVICE_GROUPS.map((g) => (
          <div key={g} className="flex flex-col gap-0.5">
            <div className="eyebrow px-3 pb-1 text-muted-foreground">{g === "Overview" ? "Device" : g}</div>
            {fallback ? (
              DEVICE_PAGES.filter((p) => p.group === g).map((p) => (
                <NavLink
                  key={p.slug}
                  to={devicePath(fallback, p.slug)}
                  onClick={onNavigate}
                  className={(s) => item({ isActive: s.isActive && !!id })}
                >
                  {({ isActive }) => (
                    <>
                      <Bar active={isActive && !!id} />
                      <p.icon className="size-4" aria-hidden />
                      {p.label}
                    </>
                  )}
                </NavLink>
              ))
            ) : g === "Overview" ? (
              <p className="px-3 text-xs text-muted-foreground">No devices yet.</p>
            ) : null}
          </div>
        ))}
        <div className="flex flex-col gap-0.5">
          <div className="eyebrow px-3 pb-1 text-muted-foreground">Fleet</div>
          {FLEET_PAGES.map((p) => (
            <NavLink key={p.path} to={p.path} onClick={onNavigate} className={item}>
              {({ isActive }) => (
                <>
                  <Bar active={isActive} />
                  <p.icon className="size-4" aria-hidden />
                  {p.label}
                </>
              )}
            </NavLink>
          ))}
        </div>
      </nav>
      <div className="border-t pt-2">
        <AccountMenu />
      </div>
    </div>
  );
}

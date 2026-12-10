import {
  Activity,
  BellRing,
  Boxes,
  Cog,
  HeartPulse,
  LayoutDashboard,
  Link2,
  Monitor,
  RefreshCw,
  ScrollText,
  Settings,
  Stethoscope,
  Wrench,
  type LucideIcon,
} from "lucide-react";

export type DevicePage = { slug: string; label: string; icon: LucideIcon };
export const DEVICE_PAGES: DevicePage[] = [
  { slug: "dashboard", label: "Dashboard", icon: LayoutDashboard },
  { slug: "metrics", label: "Metrics", icon: Activity },
  { slug: "logs", label: "Logs", icon: ScrollText },
  { slug: "docker", label: "Docker", icon: Boxes },
  { slug: "services", label: "Services & checks", icon: HeartPulse },
  { slug: "os", label: "OS status", icon: Monitor },
  { slug: "updates", label: "Updates", icon: RefreshCw },
  { slug: "links", label: "Links", icon: Link2 },
  { slug: "diagnostics", label: "Diagnostics", icon: Stethoscope },
  { slug: "settings", label: "Settings", icon: Cog },
];
export const FLEET_PAGES: { path: string; label: string; icon: LucideIcon }[] = [
  { path: "/fleet/alerts", label: "Alerts", icon: BellRing },
  { path: "/fleet/updates", label: "Updates", icon: Wrench },
  { path: "/fleet/settings", label: "Settings", icon: Settings },
];
export const devicePath = (id: string, slug = "dashboard") => `/d/${encodeURIComponent(id)}/${slug}`;

const KEY = "spudshell.lastDevice";
export const getLastDevice = (): string | null => {
  try {
    return localStorage.getItem(KEY);
  } catch {
    return null;
  }
};
export const setLastDevice = (id: string) => {
  try {
    localStorage.setItem(KEY, id);
  } catch {
    /* storage unavailable: non-essential */
  }
};

import {
  Activity,
  BellRing,
  Boxes,
  Cog,
  GitCompare,
  HardDrive,
  ListTree,
  Network,
  ShieldAlert,
  StickyNote,
  HeartPulse,
  LayoutDashboard,
  Link2,
  Monitor,
  RefreshCw,
  ScrollText,
  Settings,
  Stethoscope,
  Wrench,
  Power,
  type LucideIcon,
} from "lucide-react";

export type DevicePage = {
  slug: string;
  label: string;
  icon: LucideIcon;
  group: "Overview" | "System" | "Services" | "Manage";
};
export const DEVICE_PAGES: DevicePage[] = [
  { slug: "dashboard", label: "Dashboard", icon: LayoutDashboard, group: "Overview" },
  { slug: "metrics", label: "Metrics", icon: Activity, group: "System" },
  { slug: "processes", label: "Processes", icon: ListTree, group: "System" },
  { slug: "storage", label: "Storage", icon: HardDrive, group: "System" },
  { slug: "network", label: "Network", icon: Network, group: "System" },
  { slug: "os", label: "OS status", icon: Monitor, group: "System" },
  { slug: "logs", label: "Logs", icon: ScrollText, group: "Services" },
  { slug: "docker", label: "Docker", icon: Boxes, group: "Services" },
  { slug: "services", label: "Services & checks", icon: HeartPulse, group: "Services" },
  { slug: "links", label: "Links", icon: Link2, group: "Services" },
  { slug: "security", label: "Security", icon: ShieldAlert, group: "Manage" },
  { slug: "notes", label: "Notes", icon: StickyNote, group: "Manage" },
  { slug: "updates", label: "Updates", icon: RefreshCw, group: "Manage" },
  { slug: "diagnostics", label: "Diagnostics", icon: Stethoscope, group: "Manage" },
  { slug: "settings", label: "Settings", icon: Cog, group: "Manage" },
];
export const DEVICE_GROUPS = ["Overview", "System", "Services", "Manage"] as const;
export const FLEET_PAGES: { path: string; label: string; icon: LucideIcon }[] = [
  { path: "/fleet/compare", label: "Compare", icon: GitCompare },
  { path: "/fleet/alerts", label: "Alerts", icon: BellRing },
  { path: "/fleet/updates", label: "Updates", icon: Wrench },
  { path: "/fleet/wake", label: "Wake-on-LAN", icon: Power },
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

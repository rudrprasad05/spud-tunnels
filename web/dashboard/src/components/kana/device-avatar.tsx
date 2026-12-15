import {
  Archive,
  Bot,
  Camera,
  Cctv,
  Cloud,
  Container,
  Cpu,
  Database,
  Film,
  Gamepad2,
  HardDrive,
  House,
  Laptop,
  Monitor,
  Network,
  Printer,
  Router,
  Server,
  Shield,
  Smartphone,
  Tv,
  type LucideIcon,
} from "lucide-react";
import { Initials } from "@/components/kana/initials";
import { cn } from "@/lib/utils";

/** Preset icons a device can use. Keys are stored as "preset:<key>"; keep them stable. */
export const DEVICE_ICONS: Record<string, { label: string; icon: LucideIcon }> = {
  server: { label: "Server", icon: Server },
  nvr: { label: "NVR", icon: Cctv },
  camera: { label: "Camera", icon: Camera },
  nas: { label: "NAS", icon: HardDrive },
  database: { label: "Database", icon: Database },
  laptop: { label: "Laptop", icon: Laptop },
  desktop: { label: "Desktop", icon: Monitor },
  router: { label: "Router", icon: Router },
  network: { label: "Network", icon: Network },
  firewall: { label: "Firewall", icon: Shield },
  sbc: { label: "Single-board", icon: Cpu },
  cloud: { label: "Cloud", icon: Cloud },
  docker: { label: "Containers", icon: Container },
  media: { label: "Media", icon: Film },
  tv: { label: "TV", icon: Tv },
  home: { label: "Home", icon: House },
  game: { label: "Games", icon: Gamepad2 },
  phone: { label: "Phone", icon: Smartphone },
  printer: { label: "Printer", icon: Printer },
  backup: { label: "Backup", icon: Archive },
  automation: { label: "Automation", icon: Bot },
};

/**
 * A device's avatar: its uploaded image, its preset icon, or its initials.
 * Sizing comes from className, as with Initials (size-8 by default).
 */
export function DeviceAvatar({ name, icon, className }: { name: string; icon?: string; className?: string }) {
  const base = "grid size-8 shrink-0 place-items-center overflow-hidden rounded-md";
  if (icon?.startsWith("data:image/")) {
    return <img src={icon} alt="" aria-hidden className={cn(base, "bg-accent object-cover", className)} />;
  }
  const preset = icon?.startsWith("preset:") ? DEVICE_ICONS[icon.slice(7)] : undefined;
  if (preset) {
    const Icon = preset.icon;
    return (
      <span aria-hidden className={cn(base, "bg-accent text-accent-foreground", className)}>
        <Icon className="size-[55%]" strokeWidth={2} />
      </span>
    );
  }
  return <Initials name={name} className={className} />;
}

/** Shrinks an image file to a square size×size WebP (PNG fallback) data URL, cropped to the centre. */
export async function iconFromFile(file: File, size = 96): Promise<string> {
  const bmp = await createImageBitmap(file);
  const side = Math.min(bmp.width, bmp.height);
  const canvas = document.createElement("canvas");
  canvas.width = canvas.height = size;
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("This browser cannot resize images");
  ctx.imageSmoothingQuality = "high";
  ctx.drawImage(bmp, (bmp.width - side) / 2, (bmp.height - side) / 2, side, side, 0, 0, size, size);
  bmp.close();
  let url = canvas.toDataURL("image/webp", 0.85);
  // Safari without WebP encoding returns PNG; either is accepted by the server.
  if (!url.startsWith("data:image/webp")) url = canvas.toDataURL("image/png");
  return url;
}

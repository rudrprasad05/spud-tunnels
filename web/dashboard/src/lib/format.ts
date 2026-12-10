export function formatBytes(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value)) return "Unavailable";
  if (value === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  const i = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  return `${(value / 1024 ** i).toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}
export function formatPercent(value: number | null | undefined): string {
  return value == null || !Number.isFinite(value) ? "Unavailable" : `${value.toFixed(1)}%`;
}
export function formatUptime(seconds: number | null | undefined): string {
  if (seconds == null) return "Unavailable";
  const d = Math.floor(seconds / 86400);
  const h = Math.floor((seconds % 86400) / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  if (d) return `${d}d ${h}h`;
  if (h) return `${h}h ${m}m`;
  return `${m}m`;
}
/** Relative age: "4 min ago". */
export function relativeAge(value: string | number | Date | null | undefined, now = Date.now()): string {
  if (value == null) return "never";
  const t = new Date(value).getTime();
  if (Number.isNaN(t)) return "unknown";
  const s = Math.max(0, Math.floor((now - t) / 1000));
  if (s < 10) return "just now";
  if (s < 60) return `${s} sec ago`;
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  return `${Math.floor(s / 86400)} d ago`;
}
/** Bare duration without "ago": "4 min". */
export function shortAge(value: string | number | Date | null | undefined, now = Date.now()): string {
  return relativeAge(value, now).replace(/ ago$/, "");
}
export function absoluteTime(value: string | number | Date | null | undefined): string {
  if (value == null) return "Never";
  const d = new Date(value);
  return Number.isNaN(d.getTime())
    ? "Unknown"
    : d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "medium" });
}
export function initialsOf(name: string): string {
  const parts = name.split(/[\s\-_.]+/).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase();
  return (parts[0][0] + parts[1][0]).toUpperCase();
}
/** Reduces a distro string ("Fedora Linux 43 (Workstation Edition)") to a family: linux, macos, windows. */
export function osFamily(os: string | null | undefined): string | null {
  if (!os) return null;
  const o = os.toLowerCase();
  if (/darwin|mac ?os|os ?x/.test(o)) return "macos";
  if (/windows/.test(o)) return "windows";
  if (/freebsd|openbsd|netbsd/.test(o)) return "bsd";
  return "linux";
}
export function osArch(os: string | null | undefined, arch: string | null | undefined): string {
  return [osFamily(os), arch?.toLowerCase()].filter(Boolean).join("/") || "unknown";
}
/** "1.4.0" -> "v1.4.0"; non-numeric builds such as "dev" are left alone. */
export const versionLabel = (v: string | null | undefined) => (v ? (/^\d/.test(v) ? `v${v}` : v) : null);
export function formatRate(bytesPerSec: number | null | undefined): string {
  if (bytesPerSec == null || !Number.isFinite(bytesPerSec)) return "Unavailable";
  return `${formatBytes(bytesPerSec)}/s`;
}
export function formatDuration(seconds: number | null | undefined): string {
  if (seconds == null || !Number.isFinite(seconds)) return "Unavailable";
  if (seconds < 60) return `${Math.round(seconds)}s`;
  return formatUptime(seconds);
}
/** Unix seconds -> ms for RelTime and friends. */
export const fromUnix = (s: number | null | undefined) => (s ? s * 1000 : null);

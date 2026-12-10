/**
 * Dashboard layout persistence. WID-004 says a device's layout lives on the device; that API
 * does not exist yet, so for now it is saved in this browser only (fixture). Switching to
 * the device API only changes these two functions.
 */
import defaults from "@/fixtures/dashboard-layout.json";

export type WidgetInstance = { id: string; type: string; span: number; rows: number; title?: string };
export type Layout = { version: number; widgets: WidgetInstance[] };
export const DEFAULT_LAYOUT: Layout = defaults as Layout;
const key = (deviceId: string) => `spudshell.dashboard.v1.${deviceId}`;

export function loadLayout(deviceId: string): { layout: Layout; custom: boolean } {
  try {
    const raw = localStorage.getItem(key(deviceId));
    if (raw) {
      const parsed = JSON.parse(raw) as Layout;
      if (parsed.version === 1 && Array.isArray(parsed.widgets)) return { layout: parsed, custom: true };
    }
  } catch {
    /* fall through to default */
  }
  return { layout: structuredClone(DEFAULT_LAYOUT), custom: false };
}
export function saveLayout(deviceId: string, layout: Layout) {
  localStorage.setItem(key(deviceId), JSON.stringify(layout));
}
export function clearLayout(deviceId: string) {
  localStorage.removeItem(key(deviceId));
}
export const newId = () => `w-${Math.random().toString(36).slice(2, 9)}`;

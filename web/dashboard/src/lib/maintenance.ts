/**
 * Maintenance is state the device reports (summary.maintenanceUntil), not
 * browser state: after a reboot request the device sets it, and it clears when
 * the device reports a new boot or the window ends.
 */
import type { ManagedDevice } from "@/lib/api";

export function activeMaintenance(d: Pick<ManagedDevice, "maintenanceUntil">, now = Date.now()) {
  return d.maintenanceUntil && d.maintenanceUntil * 1000 > now ? { label: "Rebooting" } : null;
}

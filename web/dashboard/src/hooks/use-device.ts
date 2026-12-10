import { useMemo } from "react";
import { useParams } from "react-router";
import { useDevice, useDevices } from "@/lib/queries";
import { activeMaintenance, useMaintenanceMap } from "@/lib/maintenance";
import { deviceStatus, maintenanceStatus, type StatusInfo } from "@/lib/status";
import type { ManagedDevice } from "@/lib/api";

export const useDeviceId = () => useParams().deviceId;

/** Status including the post-reboot maintenance state. */
export function useStatusOf(d: ManagedDevice | undefined): StatusInfo | null {
  const map = useMaintenanceMap();
  return useMemo(() => {
    if (!d) return null;
    const m = activeMaintenance(map, d);
    return m ? maintenanceStatus(m.label) : deviceStatus(d);
  }, [d, map]);
}

/** The selected device: detail query, falling back to the fleet list entry. */
export function useCurrentDevice() {
  const id = useDeviceId();
  const detail = useDevice(id);
  const list = useDevices();
  const fromList = list.data?.find((d) => d.id === id);
  const device = detail.data ?? fromList;
  const status = useStatusOf(device);
  return { id, device, detail, list, status };
}

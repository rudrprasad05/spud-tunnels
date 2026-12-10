import { useMemo } from "react";
import { useParams } from "react-router";
import { useDevice, useDevices } from "@/lib/queries";
import { deviceStatus, type StatusInfo } from "@/lib/status";
import type { ManagedDevice } from "@/lib/api";

export const useDeviceId = () => useParams().deviceId;

export function useStatusOf(d: ManagedDevice | undefined): StatusInfo | null {
  return useMemo(() => (d ? deviceStatus(d) : null), [d]);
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

/** True when a data source is on for this device. */
export const optedIn = (d: ManagedDevice | undefined, key: string) => !!d?.optins?.[key];

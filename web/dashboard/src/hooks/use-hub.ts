import { useQuery } from "@tanstack/react-query";
import { getNetworkStatus } from "@/lib/api";

/** Hub name: the local device from the network status, else a generic label. */
export function useHubName() {
  const q = useQuery({
    queryKey: ["network-status"],
    queryFn: getNetworkStatus,
    staleTime: 5 * 60_000,
    retry: 0,
  });
  return q.data?.device || "this device";
}

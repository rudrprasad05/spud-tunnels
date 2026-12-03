export type SystemInfo = {
  application: string;
  version: string;
  build_commit: string;
  build_time: string;
  environment: string;
};
export type Readiness = { status: string; database: string };
export type NetworkStatus = { network: string; device: string; device_id: string; overlay: string; control: string; revision: number };
export type Peer = { ID: string; Name: string; Overlay: string; State: string; Path: string; Revoked: boolean };
export type NetworkPeers = { peers: Peer[]; cached_revision: number };
export async function getJSON<T>(
  fetcher: typeof fetch,
  path: string,
): Promise<T> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 3000);
  try {
    const response = await fetcher(path, {
      cache: "no-store",
      signal: controller.signal,
    });
    if (!response.ok) throw new Error(`Request failed (${response.status})`);
    return (await response.json()) as T;
  } finally {
    clearTimeout(timer);
  }
}

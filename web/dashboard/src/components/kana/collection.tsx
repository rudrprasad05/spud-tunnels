import { Link } from "react-router";
import { Ban, PowerOff, TriangleAlert } from "lucide-react";
import { Button } from "@/components/ui/button";
import { EmptyState, ErrorBanner, LoadingRows } from "@/components/kana/page";
import type { Collection } from "@/lib/api";
import { ApiError } from "@/lib/api";

/**
 * Shows what a data source is doing when it has nothing to show: off (with a
 * link to turn it on), unsupported on this system, or failing. Children render
 * only when the source is supported (or errored but has earlier data).
 */
export function CollectionGate({
  deviceId,
  collection,
  title,
  optIn,
  hasData,
  children,
}: {
  deviceId: string;
  collection: Collection | undefined;
  title: string;
  optIn?: string;
  hasData?: boolean;
  children: React.ReactNode;
}) {
  if (!collection) return null;
  if (collection.state === "disabled")
    return (
      <EmptyState
        icon={<PowerOff />}
        title={`${title} collection is off`}
        description={
          <>
            Spudshell collects nothing about this device until you turn a source on.
            {optIn ? ` Turn on “${optIn}” in Settings to see this.` : ""}
          </>
        }
        action={
          <Button asChild variant="outline">
            <Link to={`/d/${encodeURIComponent(deviceId)}/settings`}>Open device settings</Link>
          </Button>
        }
      />
    );
  if (collection.state === "unsupported")
    return (
      <EmptyState
        icon={<Ban />}
        title={`${title} isn't available on this device`}
        description={collection.reason ?? "This system doesn't provide it."}
      />
    );
  if (collection.state === "error" && !hasData)
    return (
      <EmptyState
        icon={<TriangleAlert />}
        title={`${title} couldn't be collected`}
        description={collection.reason ?? "The collector reported an error."}
      />
    );
  return (
    <>
      {collection.state === "error" ? (
        <p role="status" className="flex items-center gap-2 text-xs font-bold text-warning">
          <TriangleAlert className="size-4" aria-hidden /> Latest collection failed:{" "}
          {collection.reason ?? "unknown error"}. Showing earlier data.
        </p>
      ) : null}
      {children}
    </>
  );
}

/** Loading / unreachable / error handling for a query, then the render function. */
export function QueryBoundary<T>({
  query,
  rows = 4,
  children,
}: {
  query: {
    data: T | undefined;
    isPending: boolean;
    isError: boolean;
    error: Error | null;
    refetch: () => unknown;
  };
  rows?: number;
  children: (data: T) => React.ReactNode;
}) {
  if (query.data !== undefined) return <>{children(query.data)}</>;
  if (query.isPending) return <LoadingRows rows={rows} />;
  const unreachable = query.error instanceof ApiError && query.error.unreachable;
  return (
    <ErrorBanner
      title={unreachable ? "This device can't be reached right now" : "Couldn't load this"}
      message={query.error?.message}
      onRetry={() => void query.refetch()}
    />
  );
}

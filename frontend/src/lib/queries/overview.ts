import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { AdminOverviewResponse } from "../api/types";

export const overviewKeys = {
  admin: ["overview", "admin"] as const,
};

export function useAdminOverview() {
  return useQuery({
    queryKey: overviewKeys.admin,
    queryFn: ({ signal }) =>
      apiRequest<AdminOverviewResponse>("/api/v1/admin/overview", { signal }),
    // Refresh every 30s — the snapshot drifts as devices and
    // deployments move; cheap enough on the backend (one query
    // path, sub-millisecond) that this is fine.
    refetchInterval: 30_000,
  });
}

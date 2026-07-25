import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  AdminOverviewResponse,
  MyOverviewResponse,
  OrgOverviewResponse,
} from "../api/types";

export const overviewKeys = {
  admin: ["overview", "admin"] as const,
  org: ["overview", "org"] as const,
  me: ["overview", "me"] as const,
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

// useOrgOverview backs the org-admin dashboard. The server gates
// on session-only and returns admin_org_count = 0 when the caller
// has no admin memberships; the page renders an empty state in
// that case. An optional organizationID narrows the aggregate to a
// single org (the header switcher), matching the devices list —
// the id is folded into the query key so switching refetches.
export function useOrgOverview(organizationID?: string | null) {
  return useQuery({
    queryKey: [...overviewKeys.org, organizationID ?? null] as const,
    queryFn: ({ signal }) =>
      apiRequest<OrgOverviewResponse>("/api/v1/org-overview", {
        signal,
        query: organizationID ? { organization_id: organizationID } : undefined,
      }),
    refetchInterval: 30_000,
  });
}

// useMyOverview backs the regular-user dashboard.
export function useMyOverview() {
  return useQuery({
    queryKey: overviewKeys.me,
    queryFn: ({ signal }) =>
      apiRequest<MyOverviewResponse>("/api/v1/me/overview", { signal }),
    refetchInterval: 30_000,
  });
}

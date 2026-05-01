import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  DeploymentDetail,
  DeploymentItem,
  ListDeploymentsParams,
  Page,
} from "../api/types";

// Mirrors the admin deployment query keys so creating or aborting a
// deployment from the admin side propagates to a parallel end-user
// view without a second invalidate call. See lib/queries/deployments.ts.
export const myDeploymentKeys = {
  all: ["me", "deployments"] as const,
  list: (params: ListDeploymentsParams) =>
    ["me", "deployments", "list", params] as const,
  byId: (id: string) => ["me", "deployments", "byId", id] as const,
};

export function useListMyDeployments(params: ListDeploymentsParams) {
  return useQuery({
    queryKey: myDeploymentKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<DeploymentItem>>("/api/v1/me/deployments", { signal, query: params }),
  });
}

// /me/deployments/{id} doesn't exist as a separate endpoint — the
// admin route /api/v1/deployments/{id} is auth-aware: end users get
// 404 for anything they didn't initiate, and the row otherwise.
export function useGetMyDeployment(id: string | undefined) {
  return useQuery({
    queryKey: id ? myDeploymentKeys.byId(id) : ["me", "deployments", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) => apiRequest<DeploymentDetail>(`/api/v1/deployments/${id}`, { signal }),
    refetchInterval: (query) => {
      const data = query.state.data as DeploymentDetail | undefined;
      const status = data?.deployment.status;
      if (!status) return 5000;
      const terminal = ["finished", "failed", "partial_failure", "aborted"];
      return terminal.includes(status) ? false : 5000;
    },
  });
}

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  CreateDeploymentRequest,
  DeploymentDetail,
  DeploymentItem,
  ListDeploymentsParams,
  Page,
} from "../api/types";

// The "me/deployments" prefix is invalidated alongside the
// admin-side keys whenever a deployment is created or aborted, so a
// parallel /me/deployments session refetches without a second
// invalidate call.
const meDeploymentsKey = ["me", "deployments"] as const;

export const deploymentKeys = {
  all: ["deployments"] as const,
  list: (params: ListDeploymentsParams) => ["deployments", "list", params] as const,
  byId: (id: string) => ["deployments", "byId", id] as const,
};

export function useListDeployments(params: ListDeploymentsParams) {
  return useQuery({
    queryKey: deploymentKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<DeploymentItem>>("/api/v1/deployments", { signal, query: params }),
  });
}

export function useGetDeployment(id: string | undefined) {
  return useQuery({
    queryKey: id ? deploymentKeys.byId(id) : ["deployments", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) => apiRequest<DeploymentDetail>(`/api/v1/deployments/${id}`, { signal }),
    // Polling: refetch every 5s while the deployment is non-terminal.
    refetchInterval: (query) => {
      const data = query.state.data as DeploymentDetail | undefined;
      const status = data?.deployment.status;
      if (!status) return 5000;
      const terminal = ["finished", "failed", "partial_failure", "aborted"];
      return terminal.includes(status) ? false : 5000;
    },
  });
}

export function useCreateDeployment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateDeploymentRequest) =>
      apiRequest<DeploymentDetail>("/api/v1/deployments", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: deploymentKeys.all });
      void qc.invalidateQueries({ queryKey: meDeploymentsKey });
    },
  });
}

export function useAbortDeployment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/deployments/${id}/abort`, { method: "POST" }),
    onSuccess: (_data, id) => {
      void qc.invalidateQueries({ queryKey: deploymentKeys.all });
      void qc.invalidateQueries({ queryKey: meDeploymentsKey });
      void qc.invalidateQueries({ queryKey: deploymentKeys.byId(id) });
    },
  });
}

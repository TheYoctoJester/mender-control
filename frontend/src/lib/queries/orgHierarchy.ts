import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  AddParentRequest,
  CreateOrganizationRequest,
  Organization,
  OrgRelativesResponse,
} from "../api/types";

export const hierarchyKeys = {
  parents: (id: string) => ["organizations", "byId", id, "parents"] as const,
  children: (id: string) => ["organizations", "byId", id, "children"] as const,
  ancestors: (id: string) => ["organizations", "byId", id, "ancestors"] as const,
  descendants: (id: string) => ["organizations", "byId", id, "descendants"] as const,
};

function useRelatives(
  kind: "parents" | "children" | "ancestors" | "descendants",
  orgID: string | undefined,
  fetchPath: (id: string) => Promise<OrgRelativesResponse>,
) {
  return useQuery({
    queryKey: orgID ? hierarchyKeys[kind](orgID) : ["organizations", "byId", "_", kind],
    enabled: !!orgID,
    queryFn: () => fetchPath(orgID as string),
  });
}

// Literal fetch paths (one per endpoint) keep the SPA<->API URL
// contract test able to match each against a registered route.
export const useOrgParents = (id: string | undefined) =>
  useRelatives("parents", id, (o) => apiRequest<OrgRelativesResponse>(`/api/v1/organizations/${o}/parents`));
export const useOrgChildren = (id: string | undefined) =>
  useRelatives("children", id, (o) => apiRequest<OrgRelativesResponse>(`/api/v1/organizations/${o}/children`));
export const useOrgAncestors = (id: string | undefined) =>
  useRelatives("ancestors", id, (o) => apiRequest<OrgRelativesResponse>(`/api/v1/organizations/${o}/ancestors`));
export const useOrgDescendants = (id: string | undefined) =>
  useRelatives("descendants", id, (o) => apiRequest<OrgRelativesResponse>(`/api/v1/organizations/${o}/descendants`));

// invalidateHierarchy drops every cached relatives list — a single
// edge change can affect ancestors/descendants graph-wide.
function invalidateHierarchy(qc: ReturnType<typeof useQueryClient>) {
  void qc.invalidateQueries({ queryKey: ["organizations"] });
}

export function useCreateSubOrg() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ parentID, body }: { parentID: string; body: CreateOrganizationRequest }) =>
      apiRequest<Organization>(`/api/v1/organizations/${parentID}/suborgs`, { method: "POST", body }),
    onSuccess: () => invalidateHierarchy(qc),
  });
}

export function useAddOrgParent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, body }: { orgID: string; body: AddParentRequest }) =>
      apiRequest<void>(`/api/v1/organizations/${orgID}/parents`, { method: "POST", body }),
    onSuccess: () => invalidateHierarchy(qc),
  });
}

export function useRemoveOrgParent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, parentID }: { orgID: string; parentID: string }) =>
      apiRequest<void>(`/api/v1/organizations/${orgID}/parents/${parentID}`, { method: "DELETE" }),
    onSuccess: () => invalidateHierarchy(qc),
  });
}

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  CreateRoleRequest,
  ListCapabilitiesResponse,
  ListRolesResponse,
  Role,
  UpdateRoleRequest,
} from "../api/types";

export const roleKeys = {
  forOrg: (orgID: string) => ["organizations", "byId", orgID, "roles"] as const,
};

const capabilitiesKey = ["capabilities"] as const;

// The capability catalog is static; cache it for the session.
export function useCapabilities() {
  return useQuery({
    queryKey: capabilitiesKey,
    staleTime: Infinity,
    queryFn: ({ signal }) =>
      apiRequest<ListCapabilitiesResponse>("/api/v1/capabilities", { signal }),
  });
}

export function useOrganizationRoles(orgID: string | undefined) {
  return useQuery({
    queryKey: orgID ? roleKeys.forOrg(orgID) : ["organizations", "byId", "_", "roles"],
    enabled: !!orgID,
    queryFn: ({ signal }) =>
      apiRequest<ListRolesResponse>(`/api/v1/organizations/${orgID}/roles`, { signal }),
  });
}

export function useCreateRole() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, body }: { orgID: string; body: CreateRoleRequest }) =>
      apiRequest<Role>(`/api/v1/organizations/${orgID}/roles`, { method: "POST", body }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: roleKeys.forOrg(vars.orgID) });
    },
  });
}

export function useUpdateRole() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, roleID, body }: { orgID: string; roleID: string; body: UpdateRoleRequest }) =>
      apiRequest<Role>(`/api/v1/organizations/${orgID}/roles/${roleID}`, { method: "PATCH", body }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: roleKeys.forOrg(vars.orgID) });
    },
  });
}

export function useDeleteRole() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, roleID }: { orgID: string; roleID: string }) =>
      apiRequest<void>(`/api/v1/organizations/${orgID}/roles/${roleID}`, { method: "DELETE" }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: roleKeys.forOrg(vars.orgID) });
    },
  });
}

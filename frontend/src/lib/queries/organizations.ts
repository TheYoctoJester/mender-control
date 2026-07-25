import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  AddOrganizationMemberRequest,
  CreateOrganizationRequest,
  ListOrganizationsResponse,
  MoveDeviceRequest,
  MyOrganizationsResponse,
  Organization,
  OrganizationMember,
  UpdateOrganizationMemberRequest,
  UpdateOrganizationRequest,
} from "../api/types";

export const organizationKeys = {
  all: ["organizations"] as const,
  list: () => ["organizations", "list"] as const,
  byId: (id: string) => ["organizations", "byId", id] as const,
  members: (id: string) => ["organizations", "byId", id, "members"] as const,
};

const meOrganizationsKey = ["me", "organizations"] as const;

// GET /organizations is platform-admin-only; callers that only need it
// for platform admins pass { enabled: false } otherwise to skip the 403.
export function useListOrganizations(options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: organizationKeys.list(),
    enabled: options?.enabled ?? true,
    queryFn: ({ signal }) =>
      apiRequest<ListOrganizationsResponse>("/api/v1/organizations", { signal }),
  });
}

export function useGetOrganization(id: string | undefined) {
  return useQuery({
    queryKey: id ? organizationKeys.byId(id) : ["organizations", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<Organization>(`/api/v1/organizations/${id}`, { signal }),
  });
}

export function useListOrganizationMembers(id: string | undefined) {
  return useQuery({
    queryKey: id ? organizationKeys.members(id) : ["organizations", "byId", "_", "members"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<OrganizationMember[]>(`/api/v1/organizations/${id}/members`, { signal }),
  });
}

export function useCreateOrganization() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateOrganizationRequest) =>
      apiRequest<Organization>("/api/v1/organizations", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: organizationKeys.all });
      void qc.invalidateQueries({ queryKey: meOrganizationsKey });
    },
  });
}

export function useUpdateOrganization() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateOrganizationRequest }) =>
      apiRequest<Organization>(`/api/v1/organizations/${id}`, { method: "PATCH", body }),
    onSuccess: (_data, vars) => {
      void qc.invalidateQueries({ queryKey: organizationKeys.byId(vars.id) });
      void qc.invalidateQueries({ queryKey: organizationKeys.all });
      void qc.invalidateQueries({ queryKey: meOrganizationsKey });
    },
  });
}

export function useDeleteOrganization() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/organizations/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: organizationKeys.all });
    },
  });
}

export function useAddOrganizationMember() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, body }: { orgID: string; body: AddOrganizationMemberRequest }) =>
      apiRequest<void>(`/api/v1/organizations/${orgID}/members`, {
        method: "POST",
        body,
      }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: organizationKeys.members(vars.orgID) });
      void qc.invalidateQueries({ queryKey: meOrganizationsKey });
    },
  });
}

export function useUpdateOrganizationMember() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({
      orgID,
      userID,
      body,
    }: {
      orgID: string;
      userID: string;
      body: UpdateOrganizationMemberRequest;
    }) =>
      apiRequest<void>(`/api/v1/organizations/${orgID}/members/${userID}`, {
        method: "PATCH",
        body,
      }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: organizationKeys.members(vars.orgID) });
    },
  });
}

export function useRemoveOrganizationMember() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, userID }: { orgID: string; userID: string }) =>
      apiRequest<void>(`/api/v1/organizations/${orgID}/members/${userID}`, {
        method: "DELETE",
      }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: organizationKeys.members(vars.orgID) });
      void qc.invalidateQueries({ queryKey: meOrganizationsKey });
    },
  });
}

export function useMyOrganizations(options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: meOrganizationsKey,
    enabled: options?.enabled ?? true,
    queryFn: ({ signal }) =>
      apiRequest<MyOrganizationsResponse>("/api/v1/me/organizations", { signal }),
  });
}

// PATCH /api/v1/devices/{id}/organization — platform admin moves a
// device between orgs. Lives here rather than in the devices
// queries module because it's an organization concern; the device
// list is invalidated as a side-effect so a refetched /devices
// page reflects the move.
export function useMoveDeviceToOrganization() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ deviceID, body }: { deviceID: string; body: MoveDeviceRequest }) =>
      apiRequest<void>(`/api/v1/devices/${deviceID}/organization`, {
        method: "PATCH",
        body,
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["devices"] });
      void qc.invalidateQueries({ queryKey: ["me", "devices"] });
    },
  });
}

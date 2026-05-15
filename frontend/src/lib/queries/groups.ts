import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest, apiUpload } from "../api/client";
import type {
  CreateGroupRequest,
  DeviceListItem,
  Group,
  ListGroupsResponse,
  Page,
  UpdateGroupRequest,
} from "../api/types";

export const groupKeys = {
  all: ["groups"] as const,
  forOrg: (orgID: string) => ["groups", "forOrg", orgID] as const,
  byId: (id: string) => ["groups", "byId", id] as const,
  devices: (id: string) => ["groups", "byId", id, "devices"] as const,
  mine: ["me", "groups"] as const,
};

export function useListGroupsForOrg(orgID: string | undefined) {
  return useQuery({
    queryKey: orgID ? groupKeys.forOrg(orgID) : ["groups", "forOrg", "_"],
    enabled: !!orgID,
    queryFn: ({ signal }) =>
      apiRequest<ListGroupsResponse>(`/api/v1/organizations/${orgID}/groups`, { signal }),
  });
}

export function useGetGroup(id: string | undefined) {
  return useQuery({
    queryKey: id ? groupKeys.byId(id) : ["groups", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<Group>(`/api/v1/groups/${id}`, { signal }),
  });
}

export function useListGroupDevices(id: string | undefined) {
  return useQuery({
    queryKey: id ? groupKeys.devices(id) : ["groups", "byId", "_", "devices"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<Page<DeviceListItem>>(`/api/v1/groups/${id}/devices`, { signal }),
  });
}

export function useCreateGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, body }: { orgID: string; body: CreateGroupRequest }) =>
      apiRequest<Group>(`/api/v1/organizations/${orgID}/groups`, {
        method: "POST",
        body,
      }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: groupKeys.forOrg(vars.orgID) });
      void qc.invalidateQueries({ queryKey: groupKeys.mine });
    },
  });
}

export function useUpdateGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateGroupRequest }) =>
      apiRequest<Group>(`/api/v1/groups/${id}`, { method: "PATCH", body }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: groupKeys.byId(vars.id) });
      void qc.invalidateQueries({ queryKey: groupKeys.all });
      void qc.invalidateQueries({ queryKey: groupKeys.mine });
    },
  });
}

export function useDeleteGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/groups/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: groupKeys.all });
      void qc.invalidateQueries({ queryKey: groupKeys.mine });
    },
  });
}

export function useAddDeviceToGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ groupID, deviceID }: { groupID: string; deviceID: string }) =>
      apiRequest<void>(`/api/v1/groups/${groupID}/devices/${deviceID}`, {
        method: "POST",
      }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: groupKeys.devices(vars.groupID) });
      void qc.invalidateQueries({ queryKey: groupKeys.byId(vars.groupID) });
      void qc.invalidateQueries({ queryKey: groupKeys.all });
      void qc.invalidateQueries({ queryKey: ["devices"] });
    },
  });
}

export function useRemoveDeviceFromGroup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ groupID, deviceID }: { groupID: string; deviceID: string }) =>
      apiRequest<void>(`/api/v1/groups/${groupID}/devices/${deviceID}`, {
        method: "DELETE",
      }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: groupKeys.devices(vars.groupID) });
      void qc.invalidateQueries({ queryKey: groupKeys.byId(vars.groupID) });
      void qc.invalidateQueries({ queryKey: groupKeys.all });
      void qc.invalidateQueries({ queryKey: ["devices"] });
    },
  });
}

export function useMyGroups() {
  return useQuery({
    queryKey: groupKeys.mine,
    queryFn: ({ signal }) =>
      apiRequest<ListGroupsResponse>("/api/v1/me/groups", { signal }),
  });
}

export function useSetGroupImage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, file }: { id: string; file: File }) =>
      apiUpload<{ id: string; url: string }>(`/api/v1/groups/${id}/image`, file, "PUT"),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: groupKeys.byId(vars.id) });
      void qc.invalidateQueries({ queryKey: groupKeys.all });
    },
  });
}

export function useClearGroupImage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/groups/${id}/image`, { method: "DELETE" }),
    onSuccess: (_d, id) => {
      void qc.invalidateQueries({ queryKey: groupKeys.byId(id) });
      void qc.invalidateQueries({ queryKey: groupKeys.all });
    },
  });
}

import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  DeploymentItem,
  DeviceDetailResponse,
  DeviceListItem,
  ListDevicesParams,
  ListDeviceTypesResponse,
  Page,
} from "../api/types";

export const deviceKeys = {
  all: ["devices"] as const,
  list: (params: ListDevicesParams) => ["devices", "list", params] as const,
  byId: (id: string) => ["devices", "byId", id] as const,
  deployments: (id: string) => ["devices", id, "deployments"] as const,
  types: () => ["devices", "device-types"] as const,
};

// Suggestion chips for the listing-create dialog. Org-scoped on
// the server (platform admin → fleet-wide; org admin → their orgs)
// so the SPA doesn't need to repeat the scope decision.
export function useListDeviceTypes() {
  return useQuery({
    queryKey: deviceKeys.types(),
    queryFn: ({ signal }) =>
      apiRequest<ListDeviceTypesResponse>("/api/v1/devices/device-types", { signal }),
  });
}

export function useListDevices(params: ListDevicesParams) {
  return useQuery({
    queryKey: deviceKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<DeviceListItem>>("/api/v1/devices", { signal, query: params }),
  });
}

export function useGetDevice(id: string | undefined) {
  return useQuery({
    queryKey: id ? deviceKeys.byId(id) : ["devices", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<DeviceDetailResponse>(`/api/v1/devices/${id}`, { signal }),
  });
}

export function useListDeviceDeployments(id: string | undefined) {
  return useQuery({
    queryKey: id ? deviceKeys.deployments(id) : ["devices", "_", "deployments"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<Page<DeploymentItem>>(`/api/v1/devices/${id}/deployments`, { signal }),
  });
}

import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  DeploymentItem,
  DeviceListItem,
  ListDevicesParams,
  Page,
} from "../api/types";

// The query key prefix matches the meDevicesKey baseline already
// invalidated by useAssignOwnership / useUnassignOwnership in
// lib/queries/ownerships.ts. That means an admin reassigning a
// device on /devices triggers an immediate refetch on a parallel
// /me/devices session — no second invalidation call needed.
export const myDeviceKeys = {
  all: ["me", "devices"] as const,
  list: (params: ListDevicesParams) => ["me", "devices", "list", params] as const,
};

export function useListMyDevices(params: ListDevicesParams) {
  return useQuery({
    queryKey: myDeviceKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<DeviceListItem>>("/api/v1/me/devices", { signal, query: params }),
  });
}

// Deployment history for a single owned device. Returns a flat
// {items: …} list (no cursor pagination on this endpoint — the
// backend bounds it at 100 entries per call, plenty for an
// end-user device).
export function useListMyDeviceDeployments(deviceID: string | undefined) {
  return useQuery({
    queryKey: deviceID ? ["me", "devices", deviceID, "deployments"] : ["me", "devices", "_"],
    enabled: !!deviceID,
    queryFn: ({ signal }) =>
      apiRequest<Page<DeploymentItem>>(
        `/api/v1/me/devices/${deviceID}/deployments`,
        { signal },
      ),
  });
}

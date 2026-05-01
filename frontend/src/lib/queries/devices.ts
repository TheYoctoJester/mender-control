import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { DeviceListItem, ListDevicesParams, Page } from "../api/types";

export const deviceKeys = {
  all: ["devices"] as const,
  list: (params: ListDevicesParams) => ["devices", "list", params] as const,
};

export function useListDevices(params: ListDevicesParams) {
  return useQuery({
    queryKey: deviceKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<DeviceListItem>>("/api/v1/devices", { signal, query: params }),
  });
}

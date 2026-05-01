import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { PatchSystemConfigRequest, SystemConfig } from "../api/types";
import { brandingKey } from "./branding";

export const sysconfigKeys = {
  config: ["system", "config"] as const,
};

export function useSystemConfig() {
  return useQuery({
    queryKey: sysconfigKeys.config,
    queryFn: ({ signal }) =>
      apiRequest<SystemConfig>("/api/v1/system/config", { signal }),
  });
}

export function usePatchSystemConfig() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: PatchSystemConfigRequest) =>
      apiRequest<SystemConfig>("/api/v1/system/config", {
        method: "PATCH",
        body: req,
      }),
    onSuccess: (data) => {
      qc.setQueryData(sysconfigKeys.config, data);
      // Branding is a subset of system_config; force a refetch so
      // the chrome reflects the change immediately.
      void qc.invalidateQueries({ queryKey: brandingKey });
    },
  });
}

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  MenderProbeRequest,
  MenderProbeResponse,
  PutMenderPATResponse,
  RotateWebhookSecretResponse,
} from "../api/types";
import { sysconfigKeys } from "./sysconfig";

export function useProbeMender() {
  return useMutation({
    mutationFn: (req: MenderProbeRequest) =>
      apiRequest<MenderProbeResponse>("/api/v1/system/mender/test", {
        method: "POST",
        body: req,
      }),
  });
}

export function usePersistMenderPAT() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: MenderProbeRequest) =>
      apiRequest<PutMenderPATResponse>("/api/v1/system/mender/pat", {
        method: "PUT",
        body: req,
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: sysconfigKeys.config });
    },
  });
}

export function useRotateWebhookSecret() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiRequest<RotateWebhookSecretResponse>("/api/v1/system/mender/webhook-secret", {
        method: "PUT",
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: sysconfigKeys.config });
    },
  });
}

// useTriggerDeviceSync enqueues a one-off device_sync worker job.
// Used by the Devices page's "Sync now" button so an admin doesn't
// have to wait up to one full device_sync_interval after persisting
// a PAT or after a fleet change on the Mender side.
export function useTriggerDeviceSync() {
  return useMutation({
    mutationFn: () =>
      apiRequest<void>("/api/v1/system/mender/sync-devices", {
        method: "POST",
      }),
  });
}

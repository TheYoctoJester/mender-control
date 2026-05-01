import { useMutation, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { AssignOwnershipRequest, OwnershipResponse } from "../api/types";
import { deviceKeys } from "./devices";

// We invalidate every device-list query (admin and end-user) on any
// ownership write. Owner reassignment shifts which user sees the
// device; the simplest correct invalidation is to drop both caches.
const meDevicesKey = ["me", "devices"] as const;

export function useAssignOwnership() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: AssignOwnershipRequest) =>
      apiRequest<OwnershipResponse>("/api/v1/ownerships", {
        method: "POST",
        body: req,
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: deviceKeys.all });
      void qc.invalidateQueries({ queryKey: meDevicesKey });
    },
  });
}

export function useUnassignOwnership() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (deviceID: string) =>
      apiRequest<void>(`/api/v1/ownerships/by-device/${deviceID}`, {
        method: "DELETE",
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: deviceKeys.all });
      void qc.invalidateQueries({ queryKey: meDevicesKey });
    },
  });
}

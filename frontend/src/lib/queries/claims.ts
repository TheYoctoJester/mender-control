import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  AcceptClaimResponse,
  CreateClaimByKeyRequest,
  CreateClaimRequest,
  DeviceClaim,
  ListClaimsResponse,
  RegenerateClaimKeyResponse,
  ResolveClaimRequest,
} from "../api/types";

// Query keys are designed so any claim mutation can invalidate
// the right family without listing every variant. Adjacent code
// (devices, ownerships, inbox) hooks into the same prefixes.
export const claimKeys = {
  all: ["claims"] as const,
  byDevice: (deviceID: string) => ["claims", "byDevice", deviceID] as const,
  mine: (params: { include_resolved?: boolean }) =>
    ["claims", "mine", params] as const,
};

export const meDevicesKey = ["me", "devices"] as const;
export const adminDevicesKey = ["devices"] as const;
export const inboxKey = ["inbox"] as const;

export function useListClaimsForDevice(deviceID: string | undefined) {
  return useQuery({
    queryKey: deviceID ? claimKeys.byDevice(deviceID) : ["claims", "byDevice", "_"],
    enabled: !!deviceID,
    queryFn: ({ signal }) =>
      apiRequest<ListClaimsResponse>(`/api/v1/devices/${deviceID}/claims`, { signal }),
  });
}

export function useMyClaims(params: { include_resolved?: boolean } = {}) {
  return useQuery({
    queryKey: claimKeys.mine(params),
    queryFn: ({ signal }) =>
      apiRequest<ListClaimsResponse>("/api/v1/me/claims", { signal, query: params }),
  });
}

// invalidateAfterClaimChange runs the standard set of
// invalidations for any successful claim mutation. The /me/devices
// list pill flips, the admin /devices Owner column updates, the
// inbox count + per-device claim list refresh. Centralized so the
// individual mutation hooks below stay short.
function invalidateAfterClaimChange(qc: ReturnType<typeof useQueryClient>) {
  void qc.invalidateQueries({ queryKey: claimKeys.all });
  void qc.invalidateQueries({ queryKey: inboxKey });
  void qc.invalidateQueries({ queryKey: meDevicesKey });
  void qc.invalidateQueries({ queryKey: adminDevicesKey });
}

export function useCreateClaim() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ deviceID, body }: { deviceID: string; body: CreateClaimRequest }) =>
      apiRequest<DeviceClaim>(`/api/v1/devices/${deviceID}/claim`, {
        method: "POST",
        body,
      }),
    onSuccess: () => invalidateAfterClaimChange(qc),
  });
}

// By-key claim: the SPA path that replaces the inline Claim
// button on org-peer device rows. Backend resolves the key to a
// device and creates a pending claim; admin still confirms via
// /inbox.
export function useCreateClaimByKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: CreateClaimByKeyRequest) =>
      apiRequest<DeviceClaim>(`/api/v1/me/claims/by-key`, {
        method: "POST",
        body,
      }),
    onSuccess: () => invalidateAfterClaimChange(qc),
  });
}

// Admin-only claim-key rotation. The returned key is the new
// value; the old one stops working immediately.
export function useRegenerateClaimKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (deviceID: string) =>
      apiRequest<RegenerateClaimKeyResponse>(
        `/api/v1/devices/${deviceID}/claim-key/regenerate`,
        { method: "POST" },
      ),
    onSuccess: (_data, deviceID) => {
      void qc.invalidateQueries({ queryKey: adminDevicesKey });
      void qc.invalidateQueries({ queryKey: ["devices", "byId", deviceID] });
    },
  });
}

export function useCancelMyClaim() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (deviceID: string) =>
      apiRequest<void>(`/api/v1/devices/${deviceID}/claim`, { method: "DELETE" }),
    onSuccess: () => invalidateAfterClaimChange(qc),
  });
}

export function useAcceptClaim() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ claimID, body }: { claimID: string; body: ResolveClaimRequest }) =>
      apiRequest<AcceptClaimResponse>(`/api/v1/claims/${claimID}/accept`, {
        method: "POST",
        body,
      }),
    onSuccess: () => invalidateAfterClaimChange(qc),
  });
}

export function useRejectClaim() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ claimID, body }: { claimID: string; body: ResolveClaimRequest }) =>
      apiRequest<DeviceClaim>(`/api/v1/claims/${claimID}/reject`, {
        method: "POST",
        body,
      }),
    onSuccess: () => invalidateAfterClaimChange(qc),
  });
}

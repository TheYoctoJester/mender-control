import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { AuditEvent, ListAuditParams, Page } from "../api/types";

export const auditKeys = {
  all: ["audit"] as const,
  list: (params: ListAuditParams) => ["audit", "list", params] as const,
};

export function useListAudit(params: ListAuditParams) {
  return useQuery({
    queryKey: auditKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<AuditEvent>>("/api/v1/audit", { signal, query: params }),
  });
}

// useLatestWebhookDelivery polls the audit log for the most recent
// device.event_received row. Backs the webhook-secret panel's
// "last delivery" indicator so the admin can confirm at a glance
// that signature verification is succeeding after pasting the
// rotated secret into Mender's webhook config. 30s polling matches
// the inbox badge cadence; the audit query is sub-millisecond.
//
// Pass `enabled` to gate the query — typically wired to
// system_config.mender.webhook_configured so the page doesn't
// poll the audit log every 30s when no webhook exists yet.
export function useLatestWebhookDelivery(enabled = true) {
  return useQuery({
    queryKey: ["audit", "latest-webhook"] as const,
    queryFn: ({ signal }) =>
      apiRequest<Page<AuditEvent>>("/api/v1/audit", {
        signal,
        query: { action: "device.event_received", page_size: 1 },
      }),
    refetchInterval: 30_000,
    enabled,
  });
}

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

import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { AuditEvent, ListAuditParams, Page } from "../api/types";

export const myAuditKeys = {
  all: ["me", "audit"] as const,
  list: (params: ListAuditParams) => ["me", "audit", "list", params] as const,
};

export function useListMyAudit(params: ListAuditParams = {}) {
  return useQuery({
    queryKey: myAuditKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<AuditEvent>>("/api/v1/me/audit", { signal, query: params }),
  });
}

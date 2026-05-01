import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { CatalogEntry, ListCatalogParams, Page } from "../api/types";

// Same prefix the admin-side useCreateCatalog / useUpdateCatalog /
// useDeleteCatalog mutations invalidate, so the end-user view
// refetches automatically after any admin write.
export const myCatalogKeys = {
  all: ["me", "catalog"] as const,
  list: (params: ListCatalogParams) => ["me", "catalog", "list", params] as const,
};

export function useListMyCatalog(params: ListCatalogParams) {
  return useQuery({
    queryKey: myCatalogKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<CatalogEntry>>("/api/v1/me/catalog", { signal, query: params }),
  });
}

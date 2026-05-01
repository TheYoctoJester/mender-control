import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { CatalogRelease, ListCatalogReleasesParams, Page } from "../api/types";

// Same prefix the admin-side mutations invalidate, so the
// end-user view refetches automatically after a catalog change.
export const myCatalogKeys = {
  all: ["me", "catalog"] as const,
  list: (params: ListCatalogReleasesParams) =>
    ["me", "catalog", "list", params] as const,
};

export function useListMyCatalog(params: ListCatalogReleasesParams) {
  return useQuery({
    queryKey: myCatalogKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<CatalogRelease>>("/api/v1/me/catalog", { signal, query: params }),
  });
}

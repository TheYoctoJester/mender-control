import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  CatalogEntry,
  CreateCatalogEntryRequest,
  ListCatalogParams,
  Page,
  UpdateCatalogEntryRequest,
} from "../api/types";

// "me/catalog" key prefix matches the end-user query so any
// admin-side mutation invalidates the parallel end-user view.
const meCatalogKey = ["me", "catalog"] as const;

export const catalogKeys = {
  all: ["catalog"] as const,
  list: (params: ListCatalogParams) => ["catalog", "list", params] as const,
  byId: (id: string) => ["catalog", "byId", id] as const,
};

export function useListCatalog(params: ListCatalogParams) {
  return useQuery({
    queryKey: catalogKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<CatalogEntry>>("/api/v1/catalog", { signal, query: params }),
  });
}

export function useGetCatalog(id: string | undefined) {
  return useQuery({
    queryKey: id ? catalogKeys.byId(id) : ["catalog", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) => apiRequest<CatalogEntry>(`/api/v1/catalog/${id}`, { signal }),
  });
}

export function useCreateCatalog() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateCatalogEntryRequest) =>
      apiRequest<CatalogEntry>("/api/v1/catalog", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useUpdateCatalog() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateCatalogEntryRequest }) =>
      apiRequest<CatalogEntry>(`/api/v1/catalog/${id}`, { method: "PATCH", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useDeleteCatalog() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/catalog/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

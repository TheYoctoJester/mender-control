import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  Catalog,
  CatalogDetail,
  CatalogRelease,
  CreateCatalogReleaseRequest,
  CreateCatalogRequest,
  ListCatalogReleasesParams,
  ListCatalogsResponse,
  Page,
  UpdateCatalogReleaseRequest,
  UpdateCatalogRequest,
} from "../api/types";

const meCatalogKey = ["me", "catalog"] as const;

export const catalogReleaseKeys = {
  all: ["catalog-releases"] as const,
  list: (params: ListCatalogReleasesParams) =>
    ["catalog-releases", "list", params] as const,
  byId: (id: string) => ["catalog-releases", "byId", id] as const,
};

export const catalogKeys = {
  all: ["catalogs"] as const,
  list: () => ["catalogs", "list"] as const,
  byId: (id: string) => ["catalogs", "byId", id] as const,
};

// --- Releases -------------------------------------------------------------

export function useListCatalogReleases(params: ListCatalogReleasesParams = {}) {
  return useQuery({
    queryKey: catalogReleaseKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<CatalogRelease>>("/api/v1/catalog-releases", {
        signal,
        query: params,
      }),
  });
}

export function useGetCatalogRelease(id: string | undefined) {
  return useQuery({
    queryKey: id ? catalogReleaseKeys.byId(id) : ["catalog-releases", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<CatalogRelease>(`/api/v1/catalog-releases/${id}`, { signal }),
  });
}

export function useCreateCatalogRelease() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateCatalogReleaseRequest) =>
      apiRequest<CatalogRelease>("/api/v1/catalog-releases", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogReleaseKeys.all });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useUpdateCatalogRelease() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateCatalogReleaseRequest }) =>
      apiRequest<CatalogRelease>(`/api/v1/catalog-releases/${id}`, { method: "PATCH", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogReleaseKeys.all });
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useDeleteCatalogRelease() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/catalog-releases/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogReleaseKeys.all });
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

// --- Catalogs -------------------------------------------------------------

export function useListCatalogs() {
  return useQuery({
    queryKey: catalogKeys.list(),
    queryFn: ({ signal }) =>
      apiRequest<ListCatalogsResponse>("/api/v1/catalogs", { signal }),
  });
}

export function useGetCatalog(id: string | undefined) {
  return useQuery({
    queryKey: id ? catalogKeys.byId(id) : ["catalogs", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<CatalogDetail>(`/api/v1/catalogs/${id}`, { signal }),
  });
}

export function useCreateCatalog() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateCatalogRequest) =>
      apiRequest<Catalog>("/api/v1/catalogs", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
    },
  });
}

export function useUpdateCatalog() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateCatalogRequest }) =>
      apiRequest<Catalog>(`/api/v1/catalogs/${id}`, { method: "PATCH", body }),
    onSuccess: (_data, { id }) => {
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
      void qc.invalidateQueries({ queryKey: catalogKeys.byId(id) });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useDeleteCatalog() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/catalogs/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: catalogKeys.all });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

// --- Memberships + Subscribers --------------------------------------------

export function useAddCatalogMember() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ catalogID, releaseID }: { catalogID: string; releaseID: string }) =>
      apiRequest<void>(`/api/v1/catalogs/${catalogID}/members/${releaseID}`, { method: "POST" }),
    onSuccess: (_data, { catalogID }) => {
      void qc.invalidateQueries({ queryKey: catalogKeys.byId(catalogID) });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useRemoveCatalogMember() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ catalogID, releaseID }: { catalogID: string; releaseID: string }) =>
      apiRequest<void>(`/api/v1/catalogs/${catalogID}/members/${releaseID}`, { method: "DELETE" }),
    onSuccess: (_data, { catalogID }) => {
      void qc.invalidateQueries({ queryKey: catalogKeys.byId(catalogID) });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useAddCatalogSubscriber() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ catalogID, userID }: { catalogID: string; userID: string }) =>
      apiRequest<void>(`/api/v1/catalogs/${catalogID}/subscribers/${userID}`, { method: "POST" }),
    onSuccess: (_data, { catalogID }) => {
      void qc.invalidateQueries({ queryKey: catalogKeys.byId(catalogID) });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

export function useRemoveCatalogSubscriber() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ catalogID, userID }: { catalogID: string; userID: string }) =>
      apiRequest<void>(`/api/v1/catalogs/${catalogID}/subscribers/${userID}`, { method: "DELETE" }),
    onSuccess: (_data, { catalogID }) => {
      void qc.invalidateQueries({ queryKey: catalogKeys.byId(catalogID) });
      void qc.invalidateQueries({ queryKey: meCatalogKey });
    },
  });
}

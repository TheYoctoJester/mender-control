import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  ListMenderReleasesParams,
  ListMenderReleasesResponse,
  SyncMenderReleasesResponse,
} from "../api/types";

export const menderReleaseKeys = {
  all: ["mender-releases"] as const,
  list: (params: ListMenderReleasesParams) =>
    ["mender-releases", "list", params] as const,
};

export function useListMenderReleases(params: ListMenderReleasesParams = {}) {
  return useQuery({
    queryKey: menderReleaseKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<ListMenderReleasesResponse>("/api/v1/mender-releases", {
        signal,
        query: params,
      }),
  });
}

// useTriggerMenderReleaseSync enqueues a one-off release_sync worker
// job. The actual sync runs in the background; the caller refetches
// the list a few seconds later to pick up new rows.
export function useTriggerMenderReleaseSync() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () =>
      apiRequest<SyncMenderReleasesResponse>("/api/v1/mender-releases/sync", {
        method: "POST",
      }),
    onSuccess: () => {
      // The cache refresh is async on the backend; invalidate
      // immediately so the next refetch (a few seconds later) picks
      // up the freshly-synced rows. Polling cadence on the browse
      // page handles the actual reload.
      void qc.invalidateQueries({ queryKey: menderReleaseKeys.all });
    },
  });
}

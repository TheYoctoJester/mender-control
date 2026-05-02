import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { Listing, ListListingsParams, Page } from "../api/types";

// Same prefix the admin-side mutations invalidate, so the
// end-user view refetches automatically after a channel change.
export const myListingsKeys = {
  all: ["me", "channel"] as const,
  list: (params: ListListingsParams) =>
    ["me", "channel", "list", params] as const,
};

export function useListMyChannel(params: ListListingsParams) {
  return useQuery({
    queryKey: myListingsKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<Listing>>("/api/v1/me/listings", { signal, query: params }),
  });
}

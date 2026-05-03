import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { ListMyChannelsResponse } from "../api/types";

// Keep `meChannelsKey` in sync with the literal channels.ts uses
// for cross-invalidation so an admin attach/detach/subscribe flow
// refreshes both /me/listings and /me/channels in a single click.
export const myChannelsKeys = {
  all: ["me", "channels"] as const,
  list: () => ["me", "channels", "list"] as const,
};

export function useListMyChannels() {
  return useQuery({
    queryKey: myChannelsKeys.list(),
    queryFn: ({ signal }) =>
      apiRequest<ListMyChannelsResponse>("/api/v1/me/channels", { signal }),
  });
}

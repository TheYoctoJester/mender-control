import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { InboxResponse } from "../api/types";

const inboxKey = ["inbox"] as const;
const inboxSummaryKey = ["inbox", "summary"] as const;

// useInbox returns the full inbox payload (counter + typed item
// list). Used by the Inbox page itself.
export function useInbox() {
  return useQuery({
    queryKey: inboxKey,
    queryFn: ({ signal }) =>
      apiRequest<InboxResponse>("/api/v1/me/inbox", { signal }),
  });
}

// useInboxSummary is the cheap badge-counter query for the
// AppShell sidebar. Polls every 30s; backed by the
// `?summary=true` variant that skips the items list.
export function useInboxSummary() {
  return useQuery({
    queryKey: inboxSummaryKey,
    queryFn: ({ signal }) =>
      apiRequest<InboxResponse>("/api/v1/me/inbox", {
        signal,
        query: { summary: "true" },
      }),
    refetchInterval: 30_000,
    refetchIntervalInBackground: false,
  });
}

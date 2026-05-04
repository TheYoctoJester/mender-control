import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  Channel,
  ChannelDetail,
  Listing,
  CreateListingRequest,
  CreateChannelRequest,
  ListListingsParams,
  ListChannelsResponse,
  Page,
  UpdateListingRequest,
  UpdateChannelRequest,
} from "../api/types";

const meListingsKey = ["me", "channel"] as const;
const meChannelsKey = ["me", "channels"] as const;

export const listingKeys = {
  all: ["listings"] as const,
  list: (params: ListListingsParams) =>
    ["listings", "list", params] as const,
  byId: (id: string) => ["listings", "byId", id] as const,
};

export const channelKeys = {
  all: ["channels"] as const,
  list: () => ["channels", "list"] as const,
  byId: (id: string) => ["channels", "byId", id] as const,
};

// --- Releases -------------------------------------------------------------

export function useListListings(params: ListListingsParams = {}) {
  return useQuery({
    queryKey: listingKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<Listing>>("/api/v1/listings", {
        signal,
        query: params,
      }),
  });
}

export function useGetListing(id: string | undefined) {
  return useQuery({
    queryKey: id ? listingKeys.byId(id) : ["listings", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<Listing>(`/api/v1/listings/${id}`, { signal }),
  });
}

export function useCreateListing() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateListingRequest) =>
      apiRequest<Listing>("/api/v1/listings", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: listingKeys.all });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

export function useUpdateListing() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateListingRequest }) =>
      apiRequest<Listing>(`/api/v1/listings/${id}`, { method: "PATCH", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: listingKeys.all });
      void qc.invalidateQueries({ queryKey: channelKeys.all });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

export function useDeleteListing() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/listings/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: listingKeys.all });
      void qc.invalidateQueries({ queryKey: channelKeys.all });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

// --- Channels -------------------------------------------------------------

export function useListChannels() {
  return useQuery({
    queryKey: channelKeys.list(),
    queryFn: ({ signal }) =>
      apiRequest<ListChannelsResponse>("/api/v1/channels", { signal }),
  });
}

export function useGetChannel(id: string | undefined) {
  return useQuery({
    queryKey: id ? channelKeys.byId(id) : ["channels", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) =>
      apiRequest<ChannelDetail>(`/api/v1/channels/${id}`, { signal }),
  });
}

export function useCreateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateChannelRequest) =>
      apiRequest<Channel>("/api/v1/channels", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: channelKeys.all });
    },
  });
}

export function useUpdateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateChannelRequest }) =>
      apiRequest<Channel>(`/api/v1/channels/${id}`, { method: "PATCH", body }),
    onSuccess: (_data, { id }) => {
      void qc.invalidateQueries({ queryKey: channelKeys.all });
      void qc.invalidateQueries({ queryKey: channelKeys.byId(id) });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

export function useDeleteChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      apiRequest<void>(`/api/v1/channels/${id}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: channelKeys.all });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

// --- Memberships + Subscribers --------------------------------------------

export function useAttachListing() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelID, listingID }: { channelID: string; listingID: string }) =>
      apiRequest<void>(`/api/v1/channels/${channelID}/listings/${listingID}`, { method: "POST" }),
    onSuccess: (_data, { channelID }) => {
      void qc.invalidateQueries({ queryKey: channelKeys.byId(channelID) });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

export function useDetachListing() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelID, listingID }: { channelID: string; listingID: string }) =>
      apiRequest<void>(`/api/v1/channels/${channelID}/listings/${listingID}`, { method: "DELETE" }),
    onSuccess: (_data, { channelID }) => {
      void qc.invalidateQueries({ queryKey: channelKeys.byId(channelID) });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

export function useAddChannelSubscriber() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelID, userID }: { channelID: string; userID: string }) =>
      apiRequest<void>(`/api/v1/channels/${channelID}/subscribers/${userID}`, { method: "POST" }),
    onSuccess: (_data, { channelID }) => {
      void qc.invalidateQueries({ queryKey: channelKeys.byId(channelID) });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

export function useRemoveChannelSubscriber() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelID, userID }: { channelID: string; userID: string }) =>
      apiRequest<void>(`/api/v1/channels/${channelID}/subscribers/${userID}`, { method: "DELETE" }),
    onSuccess: (_data, { channelID }) => {
      void qc.invalidateQueries({ queryKey: channelKeys.byId(channelID) });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

// Org-level subscriptions: every member of the org gains
// visibility on the channel. Mirrors the user-subscriber pair.
// Invalidations include both /me/listings and /me/channels —
// adding an org subscription expands every member's feed.
export function useAddChannelOrgSubscriber() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelID, orgID }: { channelID: string; orgID: string }) =>
      apiRequest<void>(`/api/v1/channels/${channelID}/org-subscribers/${orgID}`, { method: "POST" }),
    onSuccess: (_data, { channelID }) => {
      void qc.invalidateQueries({ queryKey: channelKeys.byId(channelID) });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

export function useRemoveChannelOrgSubscriber() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ channelID, orgID }: { channelID: string; orgID: string }) =>
      apiRequest<void>(`/api/v1/channels/${channelID}/org-subscribers/${orgID}`, { method: "DELETE" }),
    onSuccess: (_data, { channelID }) => {
      void qc.invalidateQueries({ queryKey: channelKeys.byId(channelID) });
      void qc.invalidateQueries({ queryKey: meListingsKey });
      void qc.invalidateQueries({ queryKey: meChannelsKey });
    },
  });
}

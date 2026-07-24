import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  AcceptInvitationRequest,
  AcceptInvitationResponse,
  CreateInvitationRequest,
  Invitation,
  ListInvitationsResponse,
  MyInvitationsResponse,
} from "../api/types";

export const invitationKeys = {
  forOrg: (orgID: string) => ["organizations", "byId", orgID, "invitations"] as const,
  mine: ["me", "invitations"] as const,
};

export function useOrganizationInvitations(orgID: string | undefined) {
  return useQuery({
    queryKey: orgID ? invitationKeys.forOrg(orgID) : ["organizations", "byId", "_", "invitations"],
    enabled: !!orgID,
    queryFn: ({ signal }) =>
      apiRequest<ListInvitationsResponse>(`/api/v1/organizations/${orgID}/invitations`, { signal }),
  });
}

export function useCreateInvitation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, body }: { orgID: string; body: CreateInvitationRequest }) =>
      apiRequest<Invitation>(`/api/v1/organizations/${orgID}/invitations`, { method: "POST", body }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: invitationKeys.forOrg(vars.orgID) });
    },
  });
}

export function useRevokeInvitation() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ orgID, inviteID }: { orgID: string; inviteID: string }) =>
      apiRequest<void>(`/api/v1/organizations/${orgID}/invitations/${inviteID}`, { method: "DELETE" }),
    onSuccess: (_d, vars) => {
      void qc.invalidateQueries({ queryKey: invitationKeys.forOrg(vars.orgID) });
    },
  });
}

export function useMyInvitations() {
  return useQuery({
    queryKey: invitationKeys.mine,
    queryFn: ({ signal }) => apiRequest<MyInvitationsResponse>("/api/v1/me/invitations", { signal }),
  });
}

// useAcceptInvitation posts to the public token endpoint. It is not
// tied to a query cache key (the acceptor may be anonymous).
export function useAcceptInvitation() {
  return useMutation({
    mutationFn: ({ token, body }: { token: string; body: AcceptInvitationRequest }) =>
      apiRequest<AcceptInvitationResponse>(`/api/v1/invitations/${token}/accept`, {
        method: "POST",
        body,
      }),
  });
}

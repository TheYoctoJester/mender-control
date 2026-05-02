import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type {
  CreateUserRequest,
  ListUsersParams,
  Page,
  ResetUserPasswordRequest,
  UpdateUserRequest,
  User,
} from "../api/types";

export const userKeys = {
  all: ["users"] as const,
  list: (params: ListUsersParams) => ["users", "list", params] as const,
  byId: (id: string) => ["users", "byId", id] as const,
};

export function useListUsers(params: ListUsersParams) {
  return useQuery({
    queryKey: userKeys.list(params),
    queryFn: ({ signal }) =>
      apiRequest<Page<User>>("/api/v1/users", { signal, query: params }),
  });
}

export function useGetUser(id: string | undefined) {
  return useQuery({
    queryKey: id ? userKeys.byId(id) : ["users", "byId", "_"],
    enabled: !!id,
    queryFn: ({ signal }) => apiRequest<User>(`/api/v1/users/${id}`, { signal }),
  });
}

export function useCreateUser() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (req: CreateUserRequest) =>
      apiRequest<User>("/api/v1/users", { method: "POST", body: req }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: userKeys.all });
    },
  });
}

export function useUpdateUser() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: UpdateUserRequest }) =>
      apiRequest<User>(`/api/v1/users/${id}`, { method: "PATCH", body }),
    onSuccess: (_data, vars) => {
      void qc.invalidateQueries({ queryKey: userKeys.byId(vars.id) });
      void qc.invalidateQueries({ queryKey: userKeys.all });
      // The /auth/me payload changes too if the admin renamed
      // themselves; cheap to dump the auth cache.
      void qc.invalidateQueries({ queryKey: ["auth", "me"] });
    },
  });
}

export function useResetUserPassword() {
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: ResetUserPasswordRequest }) =>
      apiRequest<void>(`/api/v1/users/${id}/password`, { method: "POST", body }),
    // No invalidations: the password is not persisted in any
    // SPA-visible state.
  });
}

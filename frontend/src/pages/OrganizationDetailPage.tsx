import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { useListUsers } from "../lib/queries/users";
import {
  organizationKeys,
  useAddOrganizationMember,
  useGetOrganization,
  useListOrganizationMembers,
  useRemoveOrganizationMember,
  useUpdateOrganization,
  useUpdateOrganizationMember,
} from "../lib/queries/organizations";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { ImageUploader } from "../lib/ui/ImageUploader";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp, humanizeUserRole } from "../lib/format";
import { lazy, Suspense } from "react";
import { useOrganizationRoles } from "../lib/queries/roles";
import { RolesCard } from "./OrganizationRolesCard";
import { InvitationsCard } from "./OrganizationInvitationsCard";
import { useAuth, useOrgCan } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";

// The hierarchy card pulls in react-flow + elkjs (a large graph
// stack). Load it lazily so those bytes stay out of the main bundle
// and only load on the org detail page.
const OrgHierarchyCard = lazy(() =>
  import("./OrgHierarchyCard").then((m) => ({ default: m.OrgHierarchyCard })),
);

// OrganizationDetailPage shows one org's metadata + members, with
// add/remove/role-change controls. The ≥1-admin invariant is
// enforced server-side; the UI surfaces the 422 cleanly.
export function OrganizationDetailPage() {
  const { id } = useParams<{ id: string }>();
  const detail = useGetOrganization(id);
  const update = useUpdateOrganization();
  const orgCan = useOrgCan(id);
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (detail.data) {
      setName(detail.data.name);
      setDescription(detail.data.description);
    }
  }, [detail.data?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  if (detail.isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (detail.isError || !detail.data) {
    return <StatePanel kind="error" error={detail.error} message="Failed to load organization." />;
  }

  const o = detail.data;
  const canEditOrg = orgCan(Cap.OrgEdit);

  async function onSaveMeta() {
    setSaveError(null);
    try {
      await update.mutateAsync({ id: o.id, body: { name, description } });
    } catch (err) {
      if (err instanceof ApiError) {
        setSaveError(err.message || "Could not save.");
        return;
      }
      setSaveError("Could not save. Network error?");
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="text-xs">
        <Link to="/organizations" className="text-slate-500 hover:underline dark:text-slate-400">
          ← All organizations
        </Link>
      </div>
      <Card>
        <CardHeader>
          <CardTitle>{o.name}</CardTitle>
        </CardHeader>
        <CardBody>
          {/* org:read shows the metadata read-only; org:edit unlocks
              the image uploader, the inputs and the Save button. */}
          {canEditOrg ? <OrgImageCard orgID={o.id} currentUrl={o.image_url} /> : null}
          <Field label="Name" htmlFor="od-name">
            <Input
              id="od-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              disabled={!canEditOrg}
            />
          </Field>
          <Field label="Description" htmlFor="od-desc">
            <Textarea
              id="od-desc"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              disabled={!canEditOrg}
            />
          </Field>
          {saveError ? (
            <div className="mt-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {saveError}
            </div>
          ) : null}
          {canEditOrg ? (
            <div className="mt-3 flex justify-end">
              <Button onClick={() => void onSaveMeta()} disabled={update.isPending}>
                {update.isPending ? "Saving…" : "Save"}
              </Button>
            </div>
          ) : null}
        </CardBody>
      </Card>

      {/* Each card governs its own visibility by the relevant read
          capability and gates its write controls internally. */}
      {orgCan(Cap.OrgViewHierarchy) ? (
        <Suspense fallback={<StatePanel kind="loading" />}>
          <OrgHierarchyCard orgID={o.id} orgName={o.name} />
        </Suspense>
      ) : null}
      {orgCan(Cap.MemberRead) ? <MembersCard orgID={o.id} /> : null}
      {orgCan(Cap.MemberAdd) ? <InvitationsCard orgID={o.id} /> : null}
      {orgCan(Cap.RoleRead) ? <RolesCard orgID={o.id} /> : null}
    </div>
  );
}

function OrgImageCard({ orgID, currentUrl }: { orgID: string; currentUrl: string | null }) {
  const qc = useQueryClient();
  return (
    <div className="mb-3">
      <ImageUploader
        label="Image"
        endpoint={`/api/v1/organizations/${orgID}/image`}
        currentUrl={currentUrl}
        maxEdgeHint={512}
        onChange={() => {
          void qc.invalidateQueries({ queryKey: organizationKeys.all });
        }}
      />
    </div>
  );
}

function MembersCard({ orgID }: { orgID: string }) {
  const { user } = useAuth();
  const orgCan = useOrgCan(orgID);
  const canAssignRole = orgCan(Cap.MemberAssignRole);
  const canRemove = orgCan(Cap.MemberRemove);
  // Adding an existing member enumerates the platform user directory
  // (GET /users, platform-admin-only), so the inline picker is
  // platform-admin-only. Non-platform org admins with member:add
  // onboard people through the Invitations card (invite by email).
  const canAddExisting = user?.role === "platform_admin";
  const members = useListOrganizationMembers(orgID);
  const users = useListUsers({ page_size: 200 }, { enabled: canAddExisting });
  const roles = useOrganizationRoles(orgID);
  const add = useAddOrganizationMember();
  const remove = useRemoveOrganizationMember();
  const updateRole = useUpdateOrganizationMember();
  const confirm = useConfirm();
  const [pickerOpen, setPickerOpen] = useState(false);
  const [selectedUser, setSelectedUser] = useState("");
  const [selectedRoleID, setSelectedRoleID] = useState("");
  const [error, setError] = useState<string | null>(null);

  const roleOptions = roles.data?.items ?? [];
  // Default the picker to the Operator role (least-privileged
  // non-viewer default) when available.
  const defaultRoleID = useMemo(
    () => roleOptions.find((r) => r.key === "operator")?.id ?? roleOptions[0]?.id ?? "",
    [roleOptions],
  );

  const candidates = useMemo(() => {
    const have = new Set((members.data ?? []).map((m) => m.user_id));
    return (users.data?.items ?? []).filter((u) => !have.has(u.id));
  }, [members.data, users.data?.items]);

  async function onAdd() {
    const roleID = selectedRoleID || defaultRoleID;
    if (!selectedUser || !roleID) return;
    setError(null);
    try {
      await add.mutateAsync({ orgID, body: { user_id: selectedUser, role_id: roleID } });
      setSelectedUser("");
      setSelectedRoleID("");
      setPickerOpen(false);
    } catch (err) {
      setError((err as Error).message ?? "Could not add member.");
    }
  }

  async function onRoleChange(userID: string, roleID: string) {
    setError(null);
    try {
      await updateRole.mutateAsync({ orgID, userID, body: { role_id: roleID } });
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        setError("That change would leave the organization without an admin.");
        return;
      }
      setError((err as Error).message ?? "Could not change role.");
    }
  }

  async function onRemove(userID: string, email: string) {
    const ok = await confirm({
      title: "Remove member?",
      body: (
        <>
          Remove <span className="font-mono">{email}</span> from this
          organization? Their device claims and ownership rows in this
          org are auto-rejected.
        </>
      ),
      confirmLabel: "Remove",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await remove.mutateAsync({ orgID, userID });
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        setError(`Cannot remove ${email}: would leave the org without an admin.`);
        return;
      }
      setError((err as Error).message ?? "Could not remove.");
    }
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Members</CardTitle>
          {canAddExisting && !pickerOpen ? (
            <Button size="sm" onClick={() => setPickerOpen(true)} disabled={!candidates.length}>
              {candidates.length ? "Add member" : "All users in org"}
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardBody>
        {pickerOpen ? (
          <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border border-slate-200 p-3 dark:border-slate-800">
            <div className="flex-1 min-w-[16rem]">
              <Field label="User" htmlFor="om-user">
                <Select
                  id="om-user"
                  value={selectedUser}
                  onChange={(e) => setSelectedUser(e.target.value)}
                >
                  <option value="">Select a user…</option>
                  {candidates.map((u) => (
                    <option key={u.id} value={u.id}>
                      {u.email} — {u.display_name}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <div className="w-48">
              <Field label="Role" htmlFor="om-role">
                <Select
                  id="om-role"
                  value={selectedRoleID || defaultRoleID}
                  onChange={(e) => setSelectedRoleID(e.target.value)}
                >
                  {roleOptions.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.name}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Button onClick={() => void onAdd()} disabled={!selectedUser || add.isPending}>
              {add.isPending ? "Adding…" : "Add"}
            </Button>
            <Button
              variant="secondary"
              onClick={() => {
                setPickerOpen(false);
                setSelectedUser("");
                setSelectedRoleID("");
                setError(null);
              }}
            >
              Cancel
            </Button>
          </div>
        ) : null}
        {error ? (
          <div className="mb-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        {members.isLoading ? (
          <StatePanel kind="loading" />
        ) : members.isError ? (
          <StatePanel kind="error" error={members.error} message="Failed to load members." />
        ) : !members.data?.length ? (
          <StatePanel kind="empty" message="No members yet. Click Add member above." />
        ) : (
          <div className="overflow-x-auto">
            <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
              <thead className="bg-slate-50 dark:bg-slate-950">
                <tr>
                  <Th>Email</Th>
                  <Th>Name</Th>
                  <Th>Role</Th>
                  <Th>Joined</Th>
                  <Th>{" "}</Th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {members.data.map((m) => (
                  <tr key={m.user_id} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                    <Td>{m.email}</Td>
                    <Td>{m.display_name}</Td>
                    <Td>
                      {canAssignRole ? (
                        <Select
                          value={m.role_id}
                          onChange={(e) => void onRoleChange(m.user_id, e.target.value)}
                        >
                          {roleOptions.map((r) => (
                            <option key={r.id} value={r.id}>
                              {r.name}
                            </option>
                          ))}
                        </Select>
                      ) : (
                        <span className="text-sm">
                          {roleOptions.find((r) => r.id === m.role_id)?.name ?? m.role_id}
                        </span>
                      )}
                    </Td>
                    <Td>
                      <span className="font-mono text-xs">{formatTimestamp(m.joined_at)}</span>
                    </Td>
                    <Td>
                      <div className="flex items-center justify-end gap-2">
                        <Pill tone={m.global_role === "platform_admin" ? "warning" : "neutral"}>
                          {humanizeUserRole(m.global_role)}
                        </Pill>
                        {canRemove ? (
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => void onRemove(m.user_id, m.email)}
                          >
                            Remove
                          </Button>
                        ) : null}
                      </div>
                    </Td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardBody>
    </Card>
  );
}

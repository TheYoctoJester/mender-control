import { useEffect, useMemo, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  useCreateGroup,
  useDeleteGroup,
  useListGroupsForOrg,
} from "../lib/queries/groups";
import { useMyOrganizations } from "../lib/queries/organizations";
import { useAuth } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { EntityThumb } from "../lib/ui/ImageUploader";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type { Group } from "../lib/api/types";

const createSchema = z.object({
  name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
});

type CreateValues = z.infer<typeof createSchema>;

// GroupsPage is the admin landing page for device groups.
// Platform admins see every org's groups via an Organization
// dropdown; org admins default to their first admin org.
// Regular members can read but can't create or delete.
export function GroupsPage() {
  const myOrgs = useMyOrganizations();
  const { can } = useAuth();
  const adminOrgs = useMemo(
    () => (myOrgs.data?.items ?? []).filter((m) => can(Cap.GroupCreate, m.organization_id)),
    [myOrgs.data?.items, can],
  );
  const orgOptions = myOrgs.data?.items ?? [];
  const [selectedOrgID, setSelectedOrgID] = useState<string>("");
  // Settle on the first available org once /me/organizations lands.
  useEffect(() => {
    if (!selectedOrgID && orgOptions.length) {
      setSelectedOrgID(orgOptions[0].organization_id);
    }
  }, [orgOptions, selectedOrgID]);

  const list = useListGroupsForOrg(selectedOrgID || undefined);
  const [createOpen, setCreateOpen] = useState(false);

  const canCreateInSelected = adminOrgs.some(
    (m) => m.organization_id === selectedOrgID,
  );

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <div>
              <CardTitle>Device groups</CardTitle>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Named buckets of devices inside an organization. A device can
                belong to many groups; use them to slice the fleet by region,
                role, or hardware cohort.
              </p>
            </div>
            <Button
              onClick={() => setCreateOpen(true)}
              disabled={!canCreateInSelected}
              title={
                canCreateInSelected
                  ? undefined
                  : "Select an organization you administer to create a group."
              }
            >
              New group
            </Button>
          </div>
        </CardHeader>
        <CardBody>
          <div className="mb-3 flex items-end gap-2">
            <Field label="Organization" htmlFor="gp-org">
              <Select
                id="gp-org"
                value={selectedOrgID}
                onChange={(e) => setSelectedOrgID(e.target.value)}
              >
                {orgOptions.length === 0 ? (
                  <option value="">No organizations</option>
                ) : (
                  orgOptions.map((o) => (
                    <option key={o.organization_id} value={o.organization_id}>
                      {o.name} ({o.role_name})
                    </option>
                  ))
                )}
              </Select>
            </Field>
          </div>
          {!selectedOrgID ? (
            <StatePanel
              kind="empty"
              message="You're not a member of any organization yet. Ask a platform admin to add you."
            />
          ) : list.isLoading ? (
            <StatePanel kind="loading" />
          ) : list.isError ? (
            <StatePanel
              kind="error"
              error={list.error}
              message="Failed to load groups."
            />
          ) : !list.data?.items.length ? (
            <StatePanel
              kind="empty"
              message={
                canCreateInSelected
                  ? "No groups in this organization yet. Click New group to create one."
                  : "No groups in this organization yet."
              }
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Name</Th>
                    <Th>Description</Th>
                    <Th>Devices</Th>
                    <Th>Updated</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((g) => (
                    <GroupRow key={g.id} g={g} canManage={canCreateInSelected} />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>

      <CreateDialog
        open={createOpen}
        orgID={selectedOrgID}
        onClose={() => setCreateOpen(false)}
      />
    </div>
  );
}

function GroupRow({ g, canManage }: { g: Group; canManage: boolean }) {
  const del = useDeleteGroup();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onDelete() {
    const ok = await confirm({
      title: "Delete group?",
      body: (
        <>
          Delete the group <code className="font-mono">{g.name}</code>?
          Device memberships are dropped; the devices themselves are not
          touched.
        </>
      ),
      confirmLabel: "Delete",
      tone: "danger",
    });
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      await del.mutateAsync(g.id);
    } catch (err) {
      setError((err as Error).message ?? "Could not delete.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <div className="flex items-center gap-2">
          <EntityThumb url={g.image_url} alt={g.name} />
          <Link
            to={`/groups/${g.id}`}
            className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
          >
            {g.name}
          </Link>
        </div>
        {error ? <div className="text-xs text-red-600">{error}</div> : null}
      </Td>
      <Td>
        <span className="text-xs text-slate-500 dark:text-slate-400">
          {g.description || "—"}
        </span>
      </Td>
      <Td>
        <span className="font-mono text-xs">{g.device_count}</span>
      </Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(g.updated_at)}</span>
      </Td>
      <Td>
        <div className="flex items-center justify-end gap-2">
          <Button
            size="sm"
            variant="secondary"
            onClick={() => navigate(`/groups/${g.id}`)}
            disabled={busy}
          >
            {canManage ? "Manage" : "View"}
          </Button>
          {canManage ? (
            <Button size="sm" variant="ghost" onClick={onDelete} disabled={busy}>
              Delete
            </Button>
          ) : null}
        </div>
      </Td>
    </tr>
  );
}

function CreateDialog({
  open,
  orgID,
  onClose,
}: {
  open: boolean;
  orgID: string;
  onClose: () => void;
}) {
  const create = useCreateGroup();
  const navigate = useNavigate();
  const [serverError, setServerError] = useState<string | null>(null);
  const form = useForm<CreateValues>({
    resolver: zodResolver(createSchema),
    defaultValues: { name: "", description: "" },
  });

  useEffect(() => {
    if (open) {
      form.reset();
      setServerError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  async function onSubmit(values: CreateValues) {
    if (!orgID) return;
    setServerError(null);
    try {
      const created = await create.mutateAsync({ orgID, body: values });
      onClose();
      navigate(`/groups/${created.id}`);
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("A group with that name already exists in this organization.");
          return;
        }
        setServerError(err.message || "Could not create group.");
        return;
      }
      setServerError("Could not create group. Network error?");
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="New group"
      description="Add devices and set an image from the detail page after creating."
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field label="Name" htmlFor="gc-name" error={form.formState.errors.name?.message}>
          <Input id="gc-name" {...form.register("name")} />
        </Field>
        <Field label="Description" htmlFor="gc-desc">
          <Textarea id="gc-desc" rows={3} {...form.register("description")} />
        </Field>
        {serverError ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {serverError}
          </div>
        ) : null}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={create.isPending}>
            {create.isPending ? "Saving…" : "Create"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  useCreateOrganization,
  useDeleteOrganization,
  useListOrganizations,
  useMyOrganizations,
} from "../lib/queries/organizations";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { EntityThumb } from "../lib/ui/ImageUploader";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { useAuth, useOrgCan } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";
import { useListUsers } from "../lib/queries/users";
import { formatTimestamp } from "../lib/format";
import type { MyOrganizationItem, Organization } from "../lib/api/types";

const createSchema = z.object({
  name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
});

type CreateValues = z.infer<typeof createSchema>;

// OrganizationsPage branches on role. Platform admins get the full
// list with create (org:create — top-level creation — is platform-only)
// and delete. Non-platform users get a read/manage view of the orgs
// they belong to, where a Delete button appears only for those holding
// org:delete (Owner); the detail page's own capability gates decide the
// rest.
export function OrganizationsPage() {
  const { user } = useAuth();
  return user?.role === "platform_admin" ? <PlatformOrgsView /> : <MyOrgsView />;
}

function PlatformOrgsView() {
  const list = useListOrganizations();
  const [createOpen, setCreateOpen] = useState(false);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <div>
              <CardTitle>Organizations</CardTitle>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Logical groupings of users and devices. Each device belongs to exactly one
                organization; users can be members or admins of any number.
              </p>
            </div>
            <Button onClick={() => setCreateOpen(true)}>Create organization</Button>
          </div>
        </CardHeader>
        <CardBody className="p-0">
          {list.isLoading ? (
            <StatePanel kind="loading" />
          ) : list.isError ? (
            <StatePanel kind="error" error={list.error} message="Failed to load organizations." />
          ) : !list.data?.items.length ? (
            <StatePanel kind="empty" message="No organizations yet. Click Create organization to add one." />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Name</Th>
                    <Th>Description</Th>
                    <Th>Updated</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((o) => (
                    <OrganizationRow key={o.id} org={o} />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>

      <CreateDialog open={createOpen} onClose={() => setCreateOpen(false)} />
    </div>
  );
}

// MyOrgsView lists the orgs the caller belongs to (GET
// /me/organizations). No create (top-level creation is platform-only);
// Delete shows per-row only for org:delete holders (Owner). Each
// row links to the detail page, which gates its own controls by the
// caller's capabilities in that org.
function MyOrgsView() {
  const list = useMyOrganizations();

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Organizations</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Organizations you belong to. Open one to see its members, roles and hierarchy;
            what you can change there depends on your role.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {list.isLoading ? (
            <StatePanel kind="loading" />
          ) : list.isError ? (
            <StatePanel kind="error" error={list.error} message="Failed to load organizations." />
          ) : !list.data?.items.length ? (
            <StatePanel kind="empty" message="You are not a member of any organization yet." />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Name</Th>
                    <Th>Your role</Th>
                    <Th>Member since</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((o) => (
                    <MyOrgRow key={o.organization_id} org={o} />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

function MyOrgRow({ org }: { org: MyOrganizationItem }) {
  const canDelete = useOrgCan(org.organization_id)(Cap.OrgDelete);
  const del = useDeleteOrganization();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onDelete() {
    const ok = await confirm({
      title: "Delete organization?",
      body: (
        <>
          Delete the organization <code className="font-mono">{org.name}</code>?
          Detach any sub-organizations and move out its devices first, or the
          delete is refused.
        </>
      ),
      confirmLabel: "Delete",
      tone: "danger",
    });
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      await del.mutateAsync(org.organization_id);
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        setError("Reassign or remove this org's devices and sub-orgs first.");
      } else {
        setError((err as Error).message ?? "Could not delete.");
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <Link
          to={`/organizations/${org.organization_id}`}
          className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
        >
          {org.name}
        </Link>
        {org.description ? (
          <div className="text-xs text-slate-500 dark:text-slate-400">{org.description}</div>
        ) : null}
        {error ? <div className="text-xs text-red-600">{error}</div> : null}
      </Td>
      <Td>
        <Pill tone="neutral">{org.role_name}</Pill>
      </Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(org.joined_at)}</span>
      </Td>
      <Td>
        <div className="flex items-center justify-end gap-2">
          <Link
            to={`/organizations/${org.organization_id}`}
            className="rounded-md border border-slate-300 px-2 py-1 text-xs text-slate-700 hover:bg-slate-100 dark:border-slate-700 dark:text-slate-300 dark:hover:bg-slate-800"
          >
            Open
          </Link>
          {canDelete ? (
            <Button size="sm" variant="ghost" onClick={onDelete} disabled={busy}>
              Delete
            </Button>
          ) : null}
        </div>
      </Td>
    </tr>
  );
}

function OrganizationRow({ org }: { org: Organization }) {
  const del = useDeleteOrganization();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onDelete() {
    const ok = await confirm({
      title: "Delete organization?",
      body: (
        <>
          Delete the organization <code className="font-mono">{org.name}</code>?
          Memberships are cascaded; devices in the org must be moved out
          first or the delete is refused.
        </>
      ),
      confirmLabel: "Delete",
      tone: "danger",
    });
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      await del.mutateAsync(org.id);
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        setError("Reassign or remove this org's devices first.");
      } else {
        setError((err as Error).message ?? "Could not delete.");
      }
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <div className="flex items-center gap-2">
          <EntityThumb url={org.image_url} alt={org.name} />
          <Link
            to={`/organizations/${org.id}`}
            className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
          >
            {org.name}
          </Link>
        </div>
        {error ? <div className="text-xs text-red-600">{error}</div> : null}
      </Td>
      <Td>
        <span className="text-xs text-slate-500 dark:text-slate-400">
          {org.description || "—"}
        </span>
      </Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(org.updated_at)}</span>
      </Td>
      <Td>
        <div className="flex items-center justify-end gap-2">
          <Button
            size="sm"
            variant="secondary"
            onClick={() => navigate(`/organizations/${org.id}`)}
            disabled={busy}
          >
            Manage
          </Button>
          <Button size="sm" variant="ghost" onClick={onDelete} disabled={busy}>
            Delete
          </Button>
        </div>
      </Td>
    </tr>
  );
}

function CreateDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const create = useCreateOrganization();
  const navigate = useNavigate();
  const [serverError, setServerError] = useState<string | null>(null);
  const [ownerID, setOwnerID] = useState("");
  // Only platform admins reach this dialog, so the user directory is
  // available for the optional initial-owner pick.
  const users = useListUsers({ page_size: 200 }, { enabled: open });
  const form = useForm<CreateValues>({
    resolver: zodResolver(createSchema),
    defaultValues: { name: "", description: "" },
  });

  useEffect(() => {
    if (open) {
      form.reset();
      setOwnerID("");
      setServerError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  async function onSubmit(values: CreateValues) {
    setServerError(null);
    try {
      const created = await create.mutateAsync({
        ...values,
        owner_user_id: ownerID || undefined,
      });
      onClose();
      // Drop the operator straight onto the new-org detail page so
      // they can add the first member right away.
      navigate(`/organizations/${created.id}`);
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("An organization already exists with that name.");
          return;
        }
        setServerError(err.message || "Could not create organization.");
        return;
      }
      setServerError("Could not create organization. Network error?");
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="New organization"
      description="Add members and reassign devices from the detail page after creating."
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field label="Name" htmlFor="oc-name" error={form.formState.errors.name?.message}>
          <Input id="oc-name" {...form.register("name")} />
        </Field>
        <Field label="Description" htmlFor="oc-desc">
          <Textarea id="oc-desc" rows={3} {...form.register("description")} />
        </Field>
        <Field
          label="Initial owner (optional)"
          htmlFor="oc-owner"
          hint="Assigns this user the Owner role so the org starts with an admin. You can also do this later from the org's Members."
        >
          <Select id="oc-owner" value={ownerID} onChange={(e) => setOwnerID(e.target.value)}>
            <option value="">No initial owner</option>
            {(users.data?.items ?? []).map((u) => (
              <option key={u.id} value={u.id}>
                {u.email} — {u.display_name}
              </option>
            ))}
          </Select>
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

import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  useCreateOrganization,
  useDeleteOrganization,
  useListOrganizations,
} from "../lib/queries/organizations";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { EntityThumb } from "../lib/ui/ImageUploader";
import { Field, Input, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type { Organization } from "../lib/api/types";

const createSchema = z.object({
  name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
});

type CreateValues = z.infer<typeof createSchema>;

// OrganizationsPage is the platform-admin landing page for the
// organizations introduced in slice 11. List + create + delete; the
// per-org detail page handles members and rename.
export function OrganizationsPage() {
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
    setServerError(null);
    try {
      const created = await create.mutateAsync(values);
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

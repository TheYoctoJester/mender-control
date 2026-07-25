import { useMemo, useState } from "react";
import {
  useCapabilities,
  useCreateRole,
  useDeleteRole,
  useOrganizationRoles,
  useUpdateRole,
} from "../lib/queries/roles";
import type { Capability, Role } from "../lib/api/types";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Input, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { useOrgCan } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";

// RolesCard lists the roles available to an org (immutable platform
// defaults plus the org's own custom roles) and lets admins author,
// edit and delete custom roles from the capability catalog.
export function RolesCard({ orgID }: { orgID: string }) {
  const canManage = useOrgCan(orgID)(Cap.RoleManage);
  const roles = useOrganizationRoles(orgID);
  const [editing, setEditing] = useState<Role | null>(null);
  const [creating, setCreating] = useState(false);
  const del = useDeleteRole();
  const confirm = useConfirm();
  const [rowError, setRowError] = useState<string | null>(null);

  async function onDelete(role: Role) {
    setRowError(null);
    const ok = await confirm({
      title: `Delete role “${role.name}”?`,
      body: "This cannot be undone. Roles that are still assigned to members cannot be deleted.",
      confirmLabel: "Delete role",
      tone: "danger",
    });
    if (!ok) return;
    try {
      await del.mutateAsync({ orgID, roleID: role.id });
    } catch (err) {
      setRowError(
        err instanceof ApiError && err.status === 422
          ? `“${role.name}” is still assigned to members; reassign them first.`
          : "Could not delete the role.",
      );
    }
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle>Roles</CardTitle>
          {canManage ? (
            <Button size="sm" onClick={() => setCreating(true)}>
              New role
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardBody>
        {roles.isLoading ? (
          <StatePanel kind="loading" />
        ) : roles.isError || !roles.data ? (
          <StatePanel kind="error" error={roles.error} message="Failed to load roles." />
        ) : (
          <>
            {rowError ? (
              <div className="mb-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
                {rowError}
              </div>
            ) : null}
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr>
                    <Th>Name</Th>
                    <Th>Kind</Th>
                    <Th>Capabilities</Th>
                    <Th> </Th>
                  </tr>
                </thead>
                <tbody>
                  {roles.data.items.map((role) => (
                    <tr key={role.id}>
                      <Td>
                        <div className="font-medium">{role.name}</div>
                        {role.description ? (
                          <div className="text-xs text-slate-500 dark:text-slate-400">
                            {role.description}
                          </div>
                        ) : null}
                      </Td>
                      <Td>
                        {role.is_default ? (
                          <Pill tone="info">Default</Pill>
                        ) : (
                          <Pill tone="neutral">Custom</Pill>
                        )}
                      </Td>
                      <Td>{role.capabilities.length}</Td>
                      <Td>
                        {role.is_default || !canManage ? (
                          <span className="text-xs text-slate-400">read-only</span>
                        ) : (
                          <div className="flex justify-end gap-2">
                            <Button size="sm" variant="secondary" onClick={() => setEditing(role)}>
                              Edit
                            </Button>
                            <Button size="sm" variant="danger" onClick={() => void onDelete(role)}>
                              Remove
                            </Button>
                          </div>
                        )}
                      </Td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </>
        )}
      </CardBody>

      {creating ? (
        <RoleDialog orgID={orgID} onClose={() => setCreating(false)} />
      ) : null}
      {editing ? (
        <RoleDialog orgID={orgID} role={editing} onClose={() => setEditing(null)} />
      ) : null}
    </Card>
  );
}

// RoleDialog authors or edits a custom role. On create the key is
// editable; on edit it is fixed (the backend keys custom roles per
// org).
function RoleDialog({ orgID, role, onClose }: { orgID: string; role?: Role; onClose: () => void }) {
  const isEdit = !!role;
  const caps = useCapabilities();
  const create = useCreateRole();
  const update = useUpdateRole();
  const [key, setKey] = useState(role?.key ?? "");
  const [name, setName] = useState(role?.name ?? "");
  const [description, setDescription] = useState(role?.description ?? "");
  const [selected, setSelected] = useState<Set<string>>(new Set(role?.capabilities ?? []));
  const [error, setError] = useState<string | null>(null);

  const grouped = useMemo(() => groupByResource(caps.data?.items ?? []), [caps.data]);

  function toggle(capKey: string) {
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(capKey)) next.delete(capKey);
      else next.add(capKey);
      return next;
    });
  }

  async function onSave() {
    setError(null);
    const capabilities = Array.from(selected);
    if (name.trim() === "" || capabilities.length === 0) {
      setError("A name and at least one capability are required.");
      return;
    }
    try {
      if (isEdit && role) {
        await update.mutateAsync({ orgID, roleID: role.id, body: { name, description, capabilities } });
      } else {
        await create.mutateAsync({ orgID, body: { key: key.trim(), name, description, capabilities } });
      }
      onClose();
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) {
        setError("A role with that key already exists in this organization.");
        return;
      }
      setError(err instanceof ApiError ? err.message || "Could not save the role." : "Could not save the role.");
    }
  }

  const pending = create.isPending || update.isPending;

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title={isEdit ? `Edit ${role?.name}` : "New custom role"}>
      <div className="flex flex-col gap-3">
        {!isEdit ? (
          <Field label="Key" htmlFor="role-key" hint="Lowercase identifier, unique within the org (e.g. deployer).">
            <Input id="role-key" value={key} onChange={(e) => setKey(e.target.value)} />
          </Field>
        ) : null}
        <Field label="Name" htmlFor="role-name">
          <Input id="role-name" value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Description" htmlFor="role-desc">
          <Textarea id="role-desc" rows={2} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>

        <div>
          <div className="mb-1 text-xs font-medium text-slate-600 dark:text-slate-300">Capabilities</div>
          {caps.isLoading ? (
            <StatePanel kind="loading" />
          ) : (
            <div className="max-h-64 overflow-y-auto rounded-md border border-slate-200 p-2 dark:border-slate-700">
              {grouped.map(([resource, items]) => (
                <fieldset key={resource} className="mb-2">
                  <legend className="text-xs font-semibold uppercase tracking-wide text-slate-400">
                    {resource}
                  </legend>
                  <div className="grid grid-cols-1 gap-1 sm:grid-cols-2">
                    {items.map((c) => (
                      <label key={c.key} className="flex items-center gap-2 text-sm">
                        <input
                          type="checkbox"
                          checked={selected.has(c.key)}
                          onChange={() => toggle(c.key)}
                        />
                        <span title={c.description}>{c.action}</span>
                      </label>
                    ))}
                  </div>
                </fieldset>
              ))}
            </div>
          )}
        </div>

        {error ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => void onSave()} disabled={pending}>
            {pending ? "Saving…" : isEdit ? "Save changes" : "Create role"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

function groupByResource(items: Capability[]): [string, Capability[]][] {
  const map = new Map<string, Capability[]>();
  for (const c of items) {
    const list = map.get(c.resource) ?? [];
    list.push(c);
    map.set(c.resource, list);
  }
  return Array.from(map.entries()).sort((a, b) => a[0].localeCompare(b[0]));
}

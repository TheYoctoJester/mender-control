import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useListDevices } from "../lib/queries/devices";
import { useTriggerDeviceSync } from "../lib/queries/mender";
import { useListOrganizationMembers, useListOrganizations } from "../lib/queries/organizations";
import { useListUsers } from "../lib/queries/users";
import { useAssignOwnership, useUnassignOwnership } from "../lib/queries/ownerships";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { EntityThumb } from "../lib/ui/ImageUploader";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { Button } from "../lib/ui/Button";
import { Dialog } from "../lib/ui/Dialog";
import { useAutoDismiss } from "../lib/ui/useAutoDismiss";
import { useUrlFilter } from "../lib/ui/useUrlFilter";
import { useCurrentOrg } from "../lib/org/context";
import { useDebouncedValue } from "../lib/ui/useDebouncedValue";
import { useAuth } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";
import { ApiError } from "../lib/api/client";
import type { DeviceListItem, DeviceStatus } from "../lib/api/types";
import { formatTimestamp } from "../lib/format";

const statusTone = {
  accepted: "success",
  pending: "warning",
  preauthorized: "neutral",
  rejected: "danger",
  noauth: "danger",
} as const;

const assignSchema = z.object({
  owner_id: z.string().uuid("Pick an end user"),
  notes: z.string().max(1000).optional().default(""),
  reassign: z.boolean().default(false),
});

type AssignValues = z.infer<typeof assignSchema>;

export function DevicesPage() {
  const [search, setSearch] = useState("");
  // Status and device_type are URL-backed so dashboard cards can
  // deep-link with the filter pre-applied (and the browser back
  // button restores the dashboard with one click).
  const [status, setStatus] = useUrlFilter<DeviceStatus | "">("status");
  const [deviceType, setDeviceType] = useUrlFilter<string>("device_type");
  const [assignTarget, setAssignTarget] = useState<DeviceListItem | null>(null);
  const debouncedSearch = useDebouncedValue(search);
  const debouncedDeviceType = useDebouncedValue(deviceType);

  const { user, can } = useAuth();
  // Ownership assign/unassign are gated per-device on ownership:manage
  // (platform admins bypass). The assignable-user directory differs by
  // role: platform admins pick from all users (GET /users); org admins
  // pick from the target device's org members (member:read).
  const isPlatformAdmin = user?.role === "platform_admin";
  const { currentOrgID } = useCurrentOrg();
  const devicesQ = useListDevices({
    q: debouncedSearch || undefined,
    status: status || undefined,
    device_type: debouncedDeviceType || undefined,
    organization_id: currentOrgID || undefined,
    page_size: 50,
  });

  // Full users list — both regular users and platform admins are
  // valid owners per 04-domain-model.md §4.2 (revised 2026-05-01).
  // Used both for the dialog dropdown and for resolving owner_id
  // → email in the table. Pagination is a later-slice concern.
  const usersQ = useListUsers({ page_size: 200 }, { enabled: isPlatformAdmin });

  const userByID = useMemo(() => {
    const map = new Map<string, { email: string; display_name: string }>();
    for (const u of usersQ.data?.items ?? []) {
      map.set(u.id, { email: u.email, display_name: u.display_name });
    }
    return map;
  }, [usersQ.data?.items]);

  // Assign-dialog candidate owners. Platform admins choose from the
  // whole directory; org admins choose from the target device's org
  // members (member:read), which is the only user list they can read.
  const assignMembersOrg =
    !isPlatformAdmin && assignTarget?.organization_id ? assignTarget.organization_id : undefined;
  const membersQ = useListOrganizationMembers(assignMembersOrg);
  const assignCandidates = useMemo(() => {
    if (isPlatformAdmin) return usersQ.data?.items ?? [];
    return (membersQ.data ?? []).map((m) => ({
      id: m.user_id,
      email: m.email,
      display_name: m.display_name,
      role: m.global_role,
    }));
  }, [isPlatformAdmin, usersQ.data?.items, membersQ.data]);

  // Slice 11: resolve organization_id → name so the table column
  // is human-readable. Org admins might not be able to fetch the
  // full /organizations list (it's platform-only), but they CAN
  // see their own orgs via /me/organizations — for the admin
  // devices list page they'll only see devices in those orgs
  // anyway. Falls back to a short UUID if the lookup is empty.
  const orgsQ = useListOrganizations();
  const orgByID = useMemo(() => {
    const map = new Map<string, string>();
    for (const o of orgsQ.data?.items ?? []) {
      map.set(o.id, o.name);
    }
    return map;
  }, [orgsQ.data?.items]);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <div>
              <CardTitle>Devices</CardTitle>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Cached from Mender Server by the device-sync worker. Refresh cadence is set in
                System config.
              </p>
            </div>
            {isPlatformAdmin ? (
              <SyncDevicesNowButton onSynced={() => devicesQ.refetch()} />
            ) : null}
          </div>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[16rem] flex-1">
              <Field label="Search" htmlFor="d-search">
                <Input
                  id="d-search"
                  placeholder="hostname, mac, artifact…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </Field>
            </div>
            <div className="w-44">
              <Field label="Status" htmlFor="d-status">
                <Select
                  id="d-status"
                  value={status}
                  onChange={(e) => setStatus(e.target.value as DeviceStatus | "")}
                >
                  <option value="">Any</option>
                  <option value="accepted">Accepted</option>
                  <option value="pending">Pending</option>
                  <option value="preauthorized">Preauthorized</option>
                  <option value="rejected">Rejected</option>
                  <option value="noauth">No auth</option>
                </Select>
              </Field>
            </div>
            <div className="w-56">
              <Field label="Device type" htmlFor="d-type">
                <Input
                  id="d-type"
                  placeholder="raspberrypi4"
                  value={deviceType}
                  onChange={(e) => setDeviceType(e.target.value)}
                />
              </Field>
            </div>
          </div>
        </CardBody>
      </Card>

      <Card>
        <CardBody className="p-0">
          {devicesQ.isLoading ? (
            <StatePanel kind="loading" />
          ) : devicesQ.isError ? (
            <StatePanel kind="error" error={devicesQ.error} message="Failed to load devices." />
          ) : !devicesQ.data?.items.length ? (
            <StatePanel
              kind="empty"
              message="No devices in the cache. The worker syncs on its configured interval; if you just persisted a PAT, give it a moment."
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Device</Th>
                    <Th>Status</Th>
                    <Th>Type</Th>
                    <Th>Organization</Th>
                    <Th>Artifact</Th>
                    <Th>Owner</Th>
                    <Th>Last seen</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {devicesQ.data.items.map((d) => (
                    <DeviceRow
                      key={d.id}
                      device={d}
                      ownerEmail={
                        d.active_owner_id
                          ? (userByID.get(d.active_owner_id)?.email ?? d.active_owner_id)
                          : null
                      }
                      orgName={d.organization_id ? (orgByID.get(d.organization_id) ?? null) : null}
                      onAssign={() => setAssignTarget(d)}
                      canManageOwnership={
                        isPlatformAdmin ||
                        (!!d.organization_id && can(Cap.OwnershipManage, d.organization_id))
                      }
                    />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>

      <AssignDialog
        device={assignTarget}
        candidates={assignCandidates}
        onClose={() => setAssignTarget(null)}
      />
    </div>
  );
}

function DeviceRow({
  device,
  ownerEmail,
  orgName,
  onAssign,
  canManageOwnership,
}: {
  device: DeviceListItem;
  ownerEmail: string | null;
  orgName: string | null;
  onAssign: () => void;
  canManageOwnership: boolean;
}) {
  const unassign = useUnassignOwnership();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onUnassign() {
    const ok = await confirm({
      title: "Unassign owner?",
      body: (
        <>
          Unassign <span className="font-mono">{ownerEmail ?? "this device's owner"}</span>?
          The Mender device authentication is unaffected — this only
          clears the local ownership record.
        </>
      ),
      confirmLabel: "Unassign",
      tone: "danger",
    });
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      await unassign.mutateAsync(device.id);
    } catch (err) {
      setError((err as Error).message ?? "Could not unassign.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <div className="flex items-center gap-2">
          <EntityThumb url={device.image_url} alt={device.name || device.id} />
          <div>
            <Link
              to={`/devices/${device.id}`}
              className="block font-mono text-xs text-slate-700 hover:underline dark:text-slate-300"
            >
              {device.id.slice(0, 8)}…
            </Link>
            {device.name ? <div className="text-xs text-slate-500">{device.name}</div> : null}
          </div>
        </div>
      </Td>
      <Td>
        <Pill tone={statusTone[device.status] ?? "neutral"}>{device.status}</Pill>
      </Td>
      <Td>{device.device_type || "—"}</Td>
      <Td>
        {device.organization_id == null ? (
          <span className="text-xs italic text-slate-500 dark:text-slate-400">
            Uncategorized
          </span>
        ) : orgName ? (
          <Link
            to={`/organizations/${device.organization_id}`}
            className="text-xs text-slate-700 hover:underline dark:text-slate-300"
          >
            {orgName}
          </Link>
        ) : (
          <span className="font-mono text-xs text-slate-400">
            {device.organization_id.slice(0, 8)}…
          </span>
        )}
      </Td>
      <Td>{device.installed_artifact || "—"}</Td>
      <Td>
        {ownerEmail ? (
          <span className="text-sm">{ownerEmail}</span>
        ) : (
          <span className="text-slate-400">—</span>
        )}
        {error ? <div className="text-xs text-red-600">{error}</div> : null}
      </Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(device.last_seen_at)}</span>
      </Td>
      <Td>
        {canManageOwnership ? (
          <div className="flex items-center justify-end gap-2">
            <Button size="sm" variant="secondary" onClick={onAssign} disabled={busy}>
              {ownerEmail ? "Change" : "Assign"}
            </Button>
            {ownerEmail ? (
              <Button size="sm" variant="ghost" onClick={onUnassign} disabled={busy}>
                Unassign
              </Button>
            ) : null}
          </div>
        ) : null}
      </Td>
    </tr>
  );
}

function AssignDialog({
  device,
  candidates,
  onClose,
}: {
  device: DeviceListItem | null;
  // Every assignable user. The dialog optgroups them by global
  // role so platform-admin targets are visually distinct from
  // regular-user targets without hiding either.
  candidates: { id: string; email: string; display_name: string; role: string }[];
  onClose: () => void;
}) {
  const assign = useAssignOwnership();
  const [serverError, setServerError] = useState<string | null>(null);

  const form = useForm<AssignValues>({
    resolver: zodResolver(assignSchema),
    defaultValues: { owner_id: "", notes: "", reassign: false },
  });

  // Reset the form whenever the dialog target changes.
  const targetID = device?.id ?? "";
  useMemo(() => {
    form.reset({ owner_id: "", notes: "", reassign: !!device?.active_owner_id });
    setServerError(null);
    // form ref is stable; eslint-deps complains about its identity but
    // re-running on it would loop the form reset. Intentionally narrow.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targetID]);

  async function onSubmit(values: AssignValues) {
    if (!device) return;
    setServerError(null);
    try {
      await assign.mutateAsync({
        device_id: device.id,
        owner_id: values.owner_id,
        notes: values.notes ?? "",
        reassign: values.reassign,
      });
      onClose();
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("That device already has an owner. Tick 'Reassign' to replace.");
          return;
        }
        if (err.status === 422) {
          setServerError(err.message || "The selected user is not a valid owner.");
          return;
        }
        setServerError(err.message || "Assignment failed.");
        return;
      }
      setServerError("Assignment failed. Network error?");
    }
  }

  return (
    <Dialog
      open={device !== null}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      title={device?.active_owner_id ? "Change owner" : "Assign owner"}
      description={
        device
          ? `Device ${device.id} (${device.device_type || "unknown type"})`
          : undefined
      }
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field
          label="Owner"
          htmlFor="ao-user"
          error={form.formState.errors.owner_id?.message}
        >
          <Select id="ao-user" {...form.register("owner_id")}>
            <option value="">Select an owner…</option>
            <OwnerOptgroup
              label="End users"
              users={candidates.filter((u) => u.role === "regular")}
            />
            <OwnerOptgroup
              label="Admins"
              users={candidates.filter((u) => u.role === "platform_admin")}
            />
          </Select>
        </Field>
        <Field label="Notes (optional)" htmlFor="ao-notes" hint="Visible to admins.">
          <Textarea id="ao-notes" {...form.register("notes")} />
        </Field>
        <label className="flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
          <input type="checkbox" className="h-4 w-4" {...form.register("reassign")} />
          Reassign — replace the existing owner if the device is already assigned.
        </label>
        {serverError ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {serverError}
          </div>
        ) : null}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={assign.isPending || !candidates.length}>
            {assign.isPending ? "Saving…" : "Save"}
          </Button>
        </div>
        {!candidates.length ? (
          <p className="text-xs text-slate-500 dark:text-slate-400">
            No users to assign yet. Create one on the Users page first.
          </p>
        ) : null}
      </form>
    </Dialog>
  );
}

function OwnerOptgroup({
  label,
  users,
}: {
  label: string;
  users: { id: string; email: string; display_name: string }[];
}) {
  if (users.length === 0) return null;
  return (
    <optgroup label={label}>
      {users.map((u) => (
        <option key={u.id} value={u.id}>
          {u.email} — {u.display_name}
        </option>
      ))}
    </optgroup>
  );
}

// SyncDevicesNowButton enqueues a one-off device_sync worker job
// (POST /api/v1/system/mender/sync-devices). On success, the
// confirmation pill appears immediately ("Sync queued") and the
// device list is refetched a beat later once the worker has had
// time to complete on a small fleet.
//
// Both the confirmation pill and the error string auto-dismiss via
// useAutoDismiss, which owns the timer cleanup; the previous nested-
// setTimeout chain leaked timers on unmount and double-clicks.
function SyncDevicesNowButton({ onSynced }: { onSynced: () => void }) {
  const trigger = useTriggerDeviceSync();
  const [confirmation, setConfirmation] = useAutoDismiss(4000);
  const [error, setError] = useAutoDismiss(6000);

  async function onClick() {
    setError(null);
    setConfirmation(null);
    try {
      await trigger.mutateAsync();
      setConfirmation("Sync queued");
      // The worker normally completes within a couple seconds on
      // a small fleet; refetch shortly after so the freshly-synced
      // rows show up. Stale-by-default React-Query keys mean a
      // race-loser refetch is harmless.
      window.setTimeout(onSynced, 1500);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not enqueue sync.");
      } else {
        setError("Could not enqueue sync. Network error?");
      }
    }
  }

  return (
    <div className="flex items-center gap-2">
      {error ? <span className="text-xs text-red-600">{error}</span> : null}
      {confirmation ? (
        <span className="text-xs text-emerald-700 dark:text-emerald-400">{confirmation}</span>
      ) : null}
      <Button
        size="sm"
        variant="secondary"
        onClick={() => void onClick()}
        disabled={trigger.isPending}
      >
        {trigger.isPending ? "Queueing…" : "Sync now"}
      </Button>
    </div>
  );
}

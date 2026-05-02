import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useListDevices } from "../lib/queries/devices";
import { useListUsers } from "../lib/queries/users";
import { useAssignOwnership, useUnassignOwnership } from "../lib/queries/ownerships";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import { Button } from "../lib/ui/Button";
import { Dialog } from "../lib/ui/Dialog";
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
  const [status, setStatus] = useState<DeviceStatus | "">("");
  const [deviceType, setDeviceType] = useState("");
  const [assignTarget, setAssignTarget] = useState<DeviceListItem | null>(null);

  const devicesQ = useListDevices({
    q: search || undefined,
    status: status || undefined,
    device_type: deviceType || undefined,
    page_size: 50,
  });

  // Full users list — both end_users and admins are valid owners
  // per 04-domain-model.md §4.2 (revised 2026-05-01). Used both
  // for the dialog dropdown and for resolving owner_id → email in
  // the table. Pagination is a later-slice concern.
  const usersQ = useListUsers({ page_size: 200 });

  const userByID = useMemo(() => {
    const map = new Map<string, { email: string; display_name: string }>();
    for (const u of usersQ.data?.items ?? []) {
      map.set(u.id, { email: u.email, display_name: u.display_name });
    }
    return map;
  }, [usersQ.data?.items]);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Devices</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Cached from Mender Server by the device-sync worker. Refresh cadence is set in
            System config.
          </p>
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
            <div className="p-8 text-center text-sm text-slate-500">Loading…</div>
          ) : devicesQ.isError ? (
            <div className="p-8 text-center text-sm text-red-600">
              {(devicesQ.error as Error)?.message ?? "Failed to load devices."}
            </div>
          ) : !devicesQ.data?.items.length ? (
            <div className="p-8 text-center text-sm text-slate-500">
              No devices in the cache. The worker syncs on its configured interval; if you just
              persisted a PAT, give it a moment.
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Device</Th>
                    <Th>Status</Th>
                    <Th>Type</Th>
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
                      onAssign={() => setAssignTarget(d)}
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
        candidates={usersQ.data?.items ?? []}
        onClose={() => setAssignTarget(null)}
      />
    </div>
  );
}

function DeviceRow({
  device,
  ownerEmail,
  onAssign,
}: {
  device: DeviceListItem;
  ownerEmail: string | null;
  onAssign: () => void;
}) {
  const unassign = useUnassignOwnership();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onRevoke() {
    if (!confirm(`Revoke ${ownerEmail ?? "owner"}'s assignment of this device?`)) return;
    setBusy(true);
    setError(null);
    try {
      await unassign.mutateAsync(device.id);
    } catch (err) {
      setError((err as Error).message ?? "Could not revoke.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <Link
          to={`/devices/${device.id}`}
          className="block font-mono text-xs text-slate-700 hover:underline dark:text-slate-300"
        >
          {device.id.slice(0, 8)}…
        </Link>
        {device.name ? <div className="text-xs text-slate-500">{device.name}</div> : null}
      </Td>
      <Td>
        <Pill tone={statusTone[device.status] ?? "neutral"}>{device.status}</Pill>
      </Td>
      <Td>{device.device_type || "—"}</Td>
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
        <div className="flex items-center justify-end gap-2">
          <Button size="sm" variant="secondary" onClick={onAssign} disabled={busy}>
            {ownerEmail ? "Change" : "Assign"}
          </Button>
          {ownerEmail ? (
            <Button size="sm" variant="ghost" onClick={onRevoke} disabled={busy}>
              Revoke
            </Button>
          ) : null}
        </div>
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
  // Every assignable user (admins + end_users). The dialog
  // optgroups them so admin targets are visually distinct from
  // end_user targets without hiding either.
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
              users={candidates.filter((u) => u.role === "end_user")}
            />
            <OwnerOptgroup
              label="Admins"
              users={candidates.filter((u) => u.role === "customer_admin")}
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

function Th({ children }: { children: React.ReactNode }) {
  return (
    <th className="px-4 py-2 text-left text-xs font-medium uppercase tracking-wide text-slate-500">
      {children}
    </th>
  );
}

function Td({ children }: { children: React.ReactNode }) {
  return <td className="px-4 py-2 text-sm">{children}</td>;
}

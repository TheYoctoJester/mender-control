import { Link, useParams } from "react-router-dom";
import { useGetDevice, useListDeviceDeployments } from "../lib/queries/devices";
import { useListUsers } from "../lib/queries/users";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";
import type { DeploymentStatus, DeviceListItem } from "../lib/api/types";

const statusTone = {
  accepted: "success",
  pending: "warning",
  preauthorized: "neutral",
  rejected: "danger",
  noauth: "danger",
} as const;

const deploymentStatusTone: Record<DeploymentStatus, "neutral" | "success" | "warning" | "danger"> = {
  pending: "neutral",
  in_progress: "warning",
  finished: "success",
  failed: "danger",
  partial_failure: "warning",
  aborted: "neutral",
};

// Admin /devices/{id} detail page. Mirror of MyDeviceDetailPage but
// adds the admin-only ownership panel (current owner email, assigned
// timestamps, who assigned) and uses the admin /devices/{id} endpoint
// (no ownership scope check). The deployment-history card is identical
// in shape; the backend endpoint differs in scoping.
export function DeviceDetailPage() {
  const { id } = useParams<{ id: string }>();
  const { data, isLoading, isError, error } = useGetDevice(id);

  if (!id) return null;
  if (isLoading) {
    return <div className="p-8 text-center text-sm text-slate-500">Loading…</div>;
  }
  if (isError || !data) {
    return (
      <div className="p-8 text-center text-sm text-red-600">
        {(error as Error)?.message ?? "Failed to load device."}
      </div>
    );
  }

  return <DeviceDetail device={data.device} ownership={data.active_ownership} />;
}

function DeviceDetail({
  device,
  ownership,
}: {
  device: DeviceListItem;
  ownership: { owner_id: string; assigned_at: string; assigned_by: string; notes: string } | null;
}) {
  const inventory = Object.entries(device.inventory_attrs ?? {});
  const deps = useListDeviceDeployments(device.id);

  return (
    <div className="flex flex-col gap-4">
      <div>
        <Link
          to="/devices"
          className="text-xs text-slate-500 hover:text-slate-700 hover:underline dark:text-slate-400 dark:hover:text-slate-200"
        >
          ← All devices
        </Link>
      </div>

      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-3">
            <span className="font-mono text-sm">{device.id}</span>
            <Pill tone={statusTone[device.status] ?? "neutral"}>{device.status}</Pill>
          </CardTitle>
          {device.name ? (
            <p className="text-xs text-slate-500 dark:text-slate-400">{device.name}</p>
          ) : null}
        </CardHeader>
        <CardBody className="grid gap-3 md:grid-cols-2">
          <Field label="Device type" value={device.device_type || "—"} />
          <Field label="Installed artifact" value={device.installed_artifact || "—"} mono />
          <Field label="Last seen" value={formatTimestamp(device.last_seen_at)} mono />
          <Field
            label="Last inventory sync"
            value={formatTimestamp(device.last_inventory_sync)}
            mono
          />
          <Field label="Created" value={formatTimestamp(device.created_at)} mono />
          <Field label="Updated" value={formatTimestamp(device.updated_at)} mono />
        </CardBody>
      </Card>

      <OwnershipCard ownership={ownership} />

      <Card>
        <CardHeader>
          <CardTitle>Deployments</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Rollouts that have targeted this device. Newest first.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {deps.isLoading ? (
            <div className="p-6 text-center text-sm text-slate-500">Loading…</div>
          ) : deps.isError ? (
            <div className="p-6 text-center text-sm text-red-600">
              {(deps.error as Error)?.message ?? "Failed to load deployments."}
            </div>
          ) : !deps.data?.items.length ? (
            <div className="p-6 text-center text-sm text-slate-500">
              No deployments have targeted this device yet.
            </div>
          ) : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {deps.data.items.map((d) => (
                <li key={d.id} className="px-4 py-3">
                  <div className="flex flex-wrap items-baseline justify-between gap-2">
                    <Link
                      to={`/deployments/${d.id}`}
                      className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
                    >
                      {d.name}
                    </Link>
                    <Pill tone={deploymentStatusTone[d.status] ?? "neutral"}>{d.status}</Pill>
                  </div>
                  <div className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                    started {formatTimestamp(d.started_at ?? d.created_at)} ·{" "}
                    {d.statistics.success + d.statistics.failed}/{d.statistics.total} done
                  </div>
                </li>
              ))}
            </ul>
          )}
        </CardBody>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Inventory</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Reported by the device on its last check-in. Read-only.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {inventory.length === 0 ? (
            <div className="p-6 text-center text-sm text-slate-500">
              No inventory attributes yet.
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {inventory
                    .sort(([a], [b]) => a.localeCompare(b))
                    .map(([name, value]) => (
                      <tr key={name} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                        <td className="w-1/3 px-4 py-2 align-top font-mono text-xs text-slate-600 dark:text-slate-400">
                          {name}
                        </td>
                        <td className="px-4 py-2 align-top font-mono text-xs">
                          {formatValue(value)}
                        </td>
                      </tr>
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

function OwnershipCard({
  ownership,
}: {
  ownership: { owner_id: string; assigned_at: string; assigned_by: string; notes: string } | null;
}) {
  const users = useListUsers({ page_size: 200 });
  const owner = ownership ? users.data?.items.find((u) => u.id === ownership.owner_id) : undefined;
  const assignedBy = ownership
    ? users.data?.items.find((u) => u.id === ownership.assigned_by)
    : undefined;

  return (
    <Card>
      <CardHeader>
        <CardTitle>Ownership</CardTitle>
      </CardHeader>
      <CardBody>
        {!ownership ? (
          <p className="text-sm text-slate-500 dark:text-slate-400">
            No active ownership. Assign one from the device list page or via{" "}
            <code>POST /api/v1/ownerships</code>.
          </p>
        ) : (
          <dl className="grid gap-3 md:grid-cols-2 text-sm">
            <div>
              <dt className="text-xs uppercase tracking-wide text-slate-500">Owner</dt>
              <dd>
                {owner?.email ?? <span className="font-mono text-xs">{ownership.owner_id}</span>}
                {owner?.display_name ? (
                  <span className="ml-2 text-xs text-slate-500 dark:text-slate-400">
                    {owner.display_name}
                  </span>
                ) : null}
              </dd>
            </div>
            <div>
              <dt className="text-xs uppercase tracking-wide text-slate-500">Assigned</dt>
              <dd className="font-mono text-xs">{formatTimestamp(ownership.assigned_at)}</dd>
            </div>
            <div>
              <dt className="text-xs uppercase tracking-wide text-slate-500">Assigned by</dt>
              <dd>
                {assignedBy?.email ?? (
                  <span className="font-mono text-xs">{ownership.assigned_by}</span>
                )}
              </dd>
            </div>
            {ownership.notes ? (
              <div>
                <dt className="text-xs uppercase tracking-wide text-slate-500">Notes</dt>
                <dd className="text-sm">{ownership.notes}</dd>
              </div>
            ) : null}
          </dl>
        )}
      </CardBody>
    </Card>
  );
}

function Field({
  label,
  value,
  mono = false,
}: {
  label: string;
  value: React.ReactNode;
  mono?: boolean;
}) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-xs uppercase tracking-wide text-slate-500">{label}</span>
      <span className={mono ? "font-mono text-xs" : "text-sm"}>{value}</span>
    </div>
  );
}

function formatValue(v: unknown): string {
  if (v === null || v === undefined) return "—";
  if (typeof v === "string") return v;
  if (typeof v === "number" || typeof v === "boolean") return String(v);
  return JSON.stringify(v);
}

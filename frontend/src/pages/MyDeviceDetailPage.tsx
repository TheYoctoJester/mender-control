import { useState } from "react";
import { Link, Navigate, useParams } from "react-router-dom";
import {
  useListMyDeviceDeployments,
  useListMyDevices,
} from "../lib/queries/myDevices";
import { useCancelMyClaim, useCreateClaim, useMyClaims } from "../lib/queries/claims";
import { useAuth } from "../lib/auth/hooks";
import { ApiError } from "../lib/api/client";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp, humanizeAutoRejectReason } from "../lib/format";
import type { DeploymentStatus, DeviceClaim, DeviceListItem } from "../lib/api/types";

const statusTone = {
  accepted: "success",
  pending: "warning",
  preauthorized: "neutral",
  rejected: "danger",
  noauth: "danger",
} as const;

// Read-only detail page for a single device. The end-user view
// doesn't need a backend GET /me/devices/{id} for slice 5.5 — the
// list endpoint returns the same DeviceListItem shape, and an end
// user owns at most a handful of devices, so reusing the list
// query and filtering by id is cheap and avoids new API surface.
export function MyDeviceDetailPage() {
  const { id } = useParams<{ id: string }>();
  // Use a generous page_size: the list query is cached by params,
  // so the same call shape MyDevicesPage uses (page_size 50) wins
  // the cache. Fetching with a different page_size would refetch.
  const { data, isLoading, isError, error } = useListMyDevices({ page_size: 50 });

  if (!id) return <Navigate to="/me/devices" replace />;

  if (isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (isError) {
    return <StatePanel kind="error" error={error} message="Failed to load device." />;
  }

  const device = data?.items.find((d) => d.id === id);
  if (!device) {
    // The id either belongs to a device the user no longer owns
    // or never owned. The list view's empty-state copy is more
    // useful than a "not found" page; bounce there.
    return <Navigate to="/me/devices" replace />;
  }

  return <DeviceDetail device={device} />;
}

const deploymentStatusTone: Record<DeploymentStatus, "neutral" | "success" | "warning" | "danger"> = {
  pending: "neutral",
  in_progress: "warning",
  finished: "success",
  failed: "danger",
  partial_failure: "warning",
  aborted: "neutral",
};

function DeviceDetail({ device }: { device: DeviceListItem }) {
  const inventory = Object.entries(device.inventory_attrs ?? {});
  const deps = useListMyDeviceDeployments(device.id);
  const { user } = useAuth();

  // Surface the caller's pending claim on this specific device (if
  // any) plus the most recent resolved claim, so a rejected user
  // sees the rejection note instead of a silent state flip.
  const myClaims = useMyClaims({ include_resolved: true });
  const myClaimForDevice = (myClaims.data?.items ?? []).find(
    (c) => c.device_id === device.id,
  );

  const ownedByMe = device.active_owner_id === user?.id;
  const canClaim = !device.active_owner_id && !ownedByMe && (!myClaimForDevice || myClaimForDevice.status !== "pending");

  return (
    <div className="flex flex-col gap-4">
      <div>
        <Link
          to="/me/devices"
          className="text-xs text-slate-500 hover:text-slate-700 hover:underline dark:text-slate-400 dark:hover:text-slate-200"
        >
          ← All devices
        </Link>
      </div>

      <ClaimBanner
        deviceID={device.id}
        deviceLabel={device.id.slice(0, 8) + "…"}
        myClaim={myClaimForDevice ?? null}
        canClaim={canClaim}
      />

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
        </CardBody>
      </Card>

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
                      to={`/me/deployments/${d.id}`}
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

// ClaimBanner shows the end-user the state of their claim on this
// specific device. Pending → "awaiting approval" + Cancel button;
// rejected/auto_rejected → the resolution note (if any) with a
// re-claim button; otherwise (no claim, or accepted/cancelled) a
// plain "Claim" button when the device is unassigned.
function ClaimBanner({
  deviceID,
  deviceLabel,
  myClaim,
  canClaim,
}: {
  deviceID: string;
  deviceLabel: string;
  myClaim: DeviceClaim | null;
  canClaim: boolean;
}) {
  const create = useCreateClaim();
  const cancel = useCancelMyClaim();
  const confirm = useConfirm();
  const [error, setError] = useState<string | null>(null);

  async function onClaim() {
    setError(null);
    try {
      await create.mutateAsync({ deviceID, body: {} });
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not claim.");
        return;
      }
      setError("Could not claim. Network error?");
    }
  }
  async function onCancel() {
    const ok = await confirm({
      title: "Cancel claim?",
      body: "Your admin will no longer see this claim. You can claim again later if the device is still unassigned.",
      confirmLabel: "Cancel claim",
      cancelLabel: "Keep claim",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await cancel.mutateAsync(deviceID);
    } catch (err) {
      setError((err as Error).message ?? "Could not cancel.");
    }
  }

  if (myClaim?.status === "pending") {
    return (
      <Card>
        <CardBody>
          <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
            <div>
              <Pill tone="warning">claim pending</Pill>
              <span className="ml-2 text-slate-600 dark:text-slate-400">
                Submitted {formatTimestamp(myClaim.created_at)}. Your organization admin will accept or reject.
              </span>
            </div>
            <Button size="sm" variant="ghost" onClick={() => void onCancel()} disabled={cancel.isPending}>
              Cancel claim
            </Button>
          </div>
          {error ? <div className="mt-2 text-xs text-red-600">{error}</div> : null}
        </CardBody>
      </Card>
    );
  }

  if (myClaim && (myClaim.status === "rejected" || myClaim.status === "auto_rejected")) {
    // For auto-rejections, resolution_note carries the
    // AutoRejectReason enum string — never appropriate to show
    // verbatim. For an admin-initiated reject, resolution_note is
    // the admin's free-text reason and we surface it as-is.
    const isAuto = myClaim.status === "auto_rejected";
    const reasonText = isAuto
      ? humanizeAutoRejectReason(myClaim.resolution_note)
      : myClaim.resolution_note
        ? `Reason: ${myClaim.resolution_note}`
        : "Your claim was not accepted.";
    return (
      <Card>
        <CardBody>
          <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
            <div>
              <Pill tone="danger">{isAuto ? "auto-rejected" : "rejected"}</Pill>
              <span className="ml-2 text-slate-600 dark:text-slate-400">
                {reasonText}
              </span>
            </div>
            {canClaim ? (
              <Button size="sm" variant="primary" onClick={() => void onClaim()} disabled={create.isPending}>
                {create.isPending ? "Claiming…" : "Claim again"}
              </Button>
            ) : null}
          </div>
          {error ? <div className="mt-2 text-xs text-red-600">{error}</div> : null}
        </CardBody>
      </Card>
    );
  }

  if (canClaim) {
    return (
      <Card>
        <CardBody>
          <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
            <div>
              <Pill tone="neutral">unassigned</Pill>
              <span className="ml-2 text-slate-600 dark:text-slate-400">
                Device {deviceLabel} has no owner yet. Claim it to ask your admin to assign it to you.
              </span>
            </div>
            <Button size="sm" variant="primary" onClick={() => void onClaim()} disabled={create.isPending}>
              {create.isPending ? "Claiming…" : "Claim"}
            </Button>
          </div>
          {error ? <div className="mt-2 text-xs text-red-600">{error}</div> : null}
        </CardBody>
      </Card>
    );
  }

  return null;
}

import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { deviceKeys, useGetDevice, useListDeviceDeployments } from "../lib/queries/devices";
import {
  useListOrganizationMembers,
  useListOrganizations,
  useMoveDeviceToOrganization,
  useMyOrganizations,
} from "../lib/queries/organizations";
import {
  useAcceptClaim,
  useListClaimsForDevice,
  useRegenerateClaimKey,
  useRejectClaim,
} from "../lib/queries/claims";
import { useUnassignOwnership } from "../lib/queries/ownerships";
import { useListUsers } from "../lib/queries/users";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { ImageUploader } from "../lib/ui/ImageUploader";
import { Field as InputField, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { copyToClipboard } from "../lib/ui/clipboard";
import { ApiError } from "../lib/api/client";
import { useAuth, useOrgCan } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";
import { formatTimestamp } from "../lib/format";
import type { DeploymentStatus, DeviceClaim, DeviceListItem } from "../lib/api/types";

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
    return <StatePanel kind="loading" />;
  }
  if (isError || !data) {
    return <StatePanel kind="error" error={error} message="Failed to load device." />;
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
  const qc = useQueryClient();
  const inventory = Object.entries(device.inventory_attrs ?? {});
  const deps = useListDeviceDeployments(device.id);
  const orgCan = useOrgCan(device.organization_id);
  const canEditDevice = orgCan(Cap.DeviceEdit);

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
        {canEditDevice ? (
          <CardBody>
            <ImageUploader
              label="Image"
              endpoint={`/api/v1/devices/${device.id}/image`}
              currentUrl={device.image_url}
              maxEdgeHint={512}
              onChange={() => {
                void qc.invalidateQueries({ queryKey: deviceKeys.all });
              }}
            />
          </CardBody>
        ) : null}
      </Card>

      <OrganizationCard device={device} ownership={ownership} />

      <ClaimKeyCard
        deviceID={device.id}
        claimKey={device.claim_key}
        canRegenerate={orgCan(Cap.DeviceManageClaimKey)}
      />

      <PendingClaimsCard
        deviceID={device.id}
        hasOwner={ownership != null}
        canReview={orgCan(Cap.ClaimReview)}
      />

      <OwnershipCard deviceID={device.id} orgID={device.organization_id} ownership={ownership} />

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

// PendingClaimsCard surfaces the slice-12 device-claim queue for
// admins looking at a single device. The list endpoint
// /api/v1/devices/{id}/claims is gated to platform admin or org
// admin of the device's org; for everyone else this card simply
// renders nothing (the query 403s and we hide the card).
function PendingClaimsCard({
  deviceID,
  hasOwner,
  canReview,
}: {
  deviceID: string;
  hasOwner: boolean;
  canReview: boolean;
}) {
  const claims = useListClaimsForDevice(deviceID);
  const accept = useAcceptClaim();
  const reject = useRejectClaim();
  const [error, setError] = useState<string | null>(null);
  // null = dialog closed; a DeviceClaim object = dialog open for that
  // claim. Keeping the whole claim around lets the dialog show
  // claimant context while collecting the rejection note.
  const [rejectTarget, setRejectTarget] = useState<DeviceClaim | null>(null);

  if (claims.isError) {
    return null; // 403 for non-admins; nothing to show.
  }
  const items = claims.data?.items ?? [];

  async function onAccept(claimID: string) {
    setError(null);
    try {
      await accept.mutateAsync({ claimID, body: {} });
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not accept.");
        return;
      }
      setError("Could not accept. Network error?");
    }
  }
  async function onReject(claimID: string, note: string) {
    setError(null);
    try {
      await reject.mutateAsync({ claimID, body: { note } });
      setRejectTarget(null);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not reject.");
        return;
      }
      setError("Could not reject. Network error?");
    }
  }

  // Card hides itself when the device has no pending claims AND
  // is currently owned: there's nothing to surface and the
  // previous "accepting auto-fails…" copy described a state that
  // can't actually occur (handleCreateClaim 422s on owned
  // devices, and direct-assign cascades existing pending claims).
  if (hasOwner && items.length === 0) {
    return null;
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Pending claims</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Members who&rsquo;ve requested this device. Accepting one auto-rejects the others.
        </p>
      </CardHeader>
      <CardBody className="p-0">
        {claims.isLoading ? (
          <StatePanel kind="loading" />
        ) : items.length === 0 ? (
          <StatePanel kind="empty" message="No pending claims for this device." />
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {items.map((c) => (
              <li key={c.id} className="flex flex-wrap items-baseline justify-between gap-3 px-4 py-3">
                <div>
                  <div className="text-sm font-medium">{c.claimant_email || c.claimant_id}</div>
                  {c.note ? (
                    <div className="mt-1 text-xs italic text-slate-600 dark:text-slate-400">
                      &ldquo;{c.note}&rdquo;
                    </div>
                  ) : null}
                  <div className="mt-1 text-xs font-mono text-slate-400">
                    {formatTimestamp(c.created_at)}
                  </div>
                </div>
                {canReview ? (
                  <div className="flex items-center gap-2">
                    <Button size="sm" variant="primary" onClick={() => void onAccept(c.id)} disabled={accept.isPending}>
                      Accept
                    </Button>
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => setRejectTarget(c)}
                      disabled={reject.isPending}
                    >
                      Reject
                    </Button>
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        )}
        {error ? (
          <div className="px-4 pb-3 text-xs text-red-600">{error}</div>
        ) : null}
      </CardBody>
      <RejectClaimDialog
        claim={rejectTarget}
        onClose={() => setRejectTarget(null)}
        onReject={onReject}
        pending={reject.isPending}
      />
    </Card>
  );
}

// RejectClaimDialog collects an optional rejection note and calls
// onReject(claimID, note). Replaces the slice-12 prompt() — that
// version returned "" on Cancel and rejected anyway; this one
// requires an explicit Reject click and lets the user back out via
// the Cancel button or the dialog's own dismiss.
function RejectClaimDialog({
  claim,
  onClose,
  onReject,
  pending,
}: {
  claim: DeviceClaim | null;
  onClose: () => void;
  onReject: (claimID: string, note: string) => Promise<void>;
  pending: boolean;
}) {
  const [note, setNote] = useState("");
  useEffect(() => {
    // Reset the textarea each time a new claim is targeted so a
    // half-typed note from a previous Reject doesn't bleed across
    // rows. Keying the effect on claim?.id is the right
    // granularity; the lint rule's "include claim" advice would
    // refire on object-identity churn from useListClaimsForDevice
    // refetches, blowing away in-progress notes during a poll.
    if (claim) setNote("");
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [claim?.id]);

  if (!claim) return null;
  return (
    <Dialog
      open={true}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="Reject claim"
      description={`${claim.claimant_email || claim.claimant_id} wants ${claim.device_id.slice(0, 8)}…`}
    >
      <div className="flex flex-col gap-3">
        <InputField label="Note (optional)" htmlFor="rj-note">
          <Textarea
            id="rj-note"
            rows={3}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Sent to the claimant. Leave blank for no reason."
          />
        </InputField>
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button onClick={() => void onReject(claim.id, note)} disabled={pending}>
            {pending ? "Rejecting…" : "Reject"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

// OrganizationCard shows the device's current org and offers a
// "Move to organization…" action to platform admins and to org admins
// holding device:reassign-org in the current org (the backend requires
// the cap in both source and target org). Everyone else sees the
// current org read-only.
function OrganizationCard({
  device,
  ownership,
}: {
  device: DeviceListItem;
  ownership: { owner_id: string; assigned_at: string; assigned_by: string; notes: string } | null;
}) {
  const { user } = useAuth();
  const isPlatformAdmin = user?.role === "platform_admin";
  const orgCan = useOrgCan(device.organization_id);
  // Reassigning needs device:reassign-org in the device's current org
  // (the backend also requires it in the target). Platform admins move
  // any device, including uncategorized ones.
  const canMove = isPlatformAdmin || orgCan(Cap.DeviceReassignOrg);
  // Resolve the org name from the role-appropriate list: platform
  // admins can enumerate all orgs; others read their own memberships.
  const allOrgs = useListOrganizations({ enabled: isPlatformAdmin });
  const myOrgs = useMyOrganizations({ enabled: !isPlatformAdmin });
  const [moveOpen, setMoveOpen] = useState(false);

  const currentOrg = useMemo(() => {
    const oid = device.organization_id;
    if (!oid) return undefined;
    if (isPlatformAdmin) {
      const o = allOrgs.data?.items.find((o) => o.id === oid);
      return o ? { id: o.id, name: o.name, description: o.description } : undefined;
    }
    const m = myOrgs.data?.items.find((m) => m.organization_id === oid);
    return m ? { id: m.organization_id, name: m.name, description: m.description } : undefined;
  }, [isPlatformAdmin, allOrgs.data?.items, myOrgs.data?.items, device.organization_id]);

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Organization</CardTitle>
          {canMove ? (
            <Button size="sm" onClick={() => setMoveOpen(true)}>
              Move to organization…
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardBody>
        <dl className="grid gap-3 text-sm md:grid-cols-2">
          <div>
            <dt className="text-xs uppercase tracking-wide text-slate-500">Current</dt>
            <dd>
              {device.organization_id == null ? (
                <span className="text-sm italic text-slate-500 dark:text-slate-400">
                  Uncategorized
                </span>
              ) : currentOrg ? (
                <Link
                  to={`/organizations/${currentOrg.id}`}
                  className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
                >
                  {currentOrg.name}
                </Link>
              ) : (
                <span className="font-mono text-xs">{device.organization_id}</span>
              )}
            </dd>
          </div>
          {currentOrg?.description ? (
            <div>
              <dt className="text-xs uppercase tracking-wide text-slate-500">Description</dt>
              <dd className="text-xs text-slate-600 dark:text-slate-400">
                {currentOrg.description}
              </dd>
            </div>
          ) : null}
        </dl>
      </CardBody>
      <MoveDeviceDialog
        open={moveOpen}
        onClose={() => setMoveOpen(false)}
        device={device}
        ownership={ownership}
      />
    </Card>
  );
}

// MoveDeviceDialog presents the org picker. Platform admins pick from
// every org (GET /organizations) and may also uncategorize; org admins
// pick from their own orgs where they hold device:reassign-org (GET
// /me/organizations). An inline warning appears when moving the device
// away from the current owner's only org — the backend's cross-org
// guard would unassign the ownership atomically, and we surface that
// consequence before the user clicks Move.
function MoveDeviceDialog({
  open,
  onClose,
  device,
  ownership,
}: {
  open: boolean;
  onClose: () => void;
  device: DeviceListItem;
  ownership: { owner_id: string } | null;
}) {
  const { user, can } = useAuth();
  const isPlatformAdmin = user?.role === "platform_admin";
  const allOrgs = useListOrganizations({ enabled: open && isPlatformAdmin });
  const myOrgs = useMyOrganizations({ enabled: open && !isPlatformAdmin });
  const move = useMoveDeviceToOrganization();
  const [selected, setSelected] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (open) {
      setSelected("");
      setError(null);
    }
  }, [open]);

  // Lookup membership of the active owner in the candidate org
  // *only* when one is picked. Done via useListOrganizationMembers
  // for the selected org; cheap.
  const targetMembers = useListOrganizationMembers(selected || undefined);
  const ownerStillMember =
    !ownership ||
    !selected ||
    !!targetMembers.data?.find((m) => m.user_id === ownership.owner_id);

  // Platform admins may target any org; others may only target orgs
  // where they hold device:reassign-org (the backend enforces the
  // same, plus the cap in the source org). Current org excluded.
  const candidates = useMemo(() => {
    const base = isPlatformAdmin
      ? (allOrgs.data?.items ?? []).map((o) => ({ id: o.id, name: o.name }))
      : (myOrgs.data?.items ?? [])
          .filter((m) => can(Cap.DeviceReassignOrg, m.organization_id))
          .map((m) => ({ id: m.organization_id, name: m.name }));
    return base.filter((o) => o.id !== device.organization_id);
  }, [isPlatformAdmin, allOrgs.data?.items, myOrgs.data?.items, can, device.organization_id]);

  async function onSubmit() {
    if (!selected) {
      setError("Pick an organization, or choose Uncategorize to clear the placement.");
      return;
    }
    setError(null);
    const target = selected === "__uncategorize__" ? null : selected;
    try {
      await move.mutateAsync({
        deviceID: device.id,
        body: { organization_id: target },
      });
      onClose();
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not move the device.");
        return;
      }
      setError("Could not move the device. Network error?");
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="Move device to organization"
      description={`Reassigns ${device.id.slice(0, 8)}… to a different organization.`}
    >
      <div className="flex flex-col gap-3">
        <InputField label="Organization" htmlFor="md-org">
          <Select id="md-org" value={selected} onChange={(e) => setSelected(e.target.value)}>
            <option value="">Select an organization…</option>
            {isPlatformAdmin && device.organization_id != null ? (
              <option value="__uncategorize__">— Uncategorize (clear placement) —</option>
            ) : null}
            {candidates.map((o) => (
              <option key={o.id} value={o.id}>
                {o.name}
              </option>
            ))}
          </Select>
        </InputField>
        {selected && ownership && !targetMembers.isLoading && !ownerStillMember ? (
          <div className="rounded-md border border-amber-300 bg-amber-50 p-2 text-xs text-amber-900 dark:border-amber-900 dark:bg-amber-950 dark:text-amber-100">
            The current owner is not a member of the target organization. The active ownership
            will be unassigned as part of this move.
          </div>
        ) : null}
        {error ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => void onSubmit()} disabled={!selected || move.isPending}>
            {move.isPending ? "Moving…" : "Move"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

function OwnershipCard({
  deviceID,
  orgID,
  ownership,
}: {
  deviceID: string;
  orgID: string | null;
  ownership: { owner_id: string; assigned_at: string; assigned_by: string; notes: string } | null;
}) {
  const { user, can } = useAuth();
  const isPlatformAdmin = user?.role === "platform_admin";
  // Unassign is gated on ownership:manage in the device's org (platform
  // admins bypass; uncategorized devices are platform-admin-only). The
  // owner/assigned-by email lookup needs the platform user directory,
  // so it only resolves for platform admins; org admins see the ids.
  const canManage = isPlatformAdmin || (!!orgID && can(Cap.OwnershipManage, orgID));
  const users = useListUsers({ page_size: 200 }, { enabled: isPlatformAdmin });
  const unassign = useUnassignOwnership();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const owner = ownership ? users.data?.items.find((u) => u.id === ownership.owner_id) : undefined;
  const assignedBy = ownership
    ? users.data?.items.find((u) => u.id === ownership.assigned_by)
    : undefined;

  async function onUnassign() {
    const ok = await confirm({
      title: "Unassign owner?",
      body: (
        <>
          Unassign <span className="font-mono">{owner?.email ?? "this device's owner"}</span>?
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
      await unassign.mutateAsync(deviceID);
    } catch (err) {
      setError((err as Error).message ?? "Could not unassign.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Ownership</CardTitle>
          {ownership && canManage ? (
            <Button size="sm" variant="ghost" onClick={() => void onUnassign()} disabled={busy}>
              Unassign
            </Button>
          ) : null}
        </div>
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
        {error ? (
          <div className="mt-3 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
      </CardBody>
    </Card>
  );
}

// ClaimKeyCard surfaces the device's claim_key on the admin
// detail page. The key is what an end user submits via the
// "Claim a device" dialog on /me/devices; admins read it here
// to re-distribute (or regenerate, if it leaked or got
// burned by the wrong user).
function ClaimKeyCard({
  deviceID,
  claimKey,
  canRegenerate,
}: {
  deviceID: string;
  claimKey?: string;
  canRegenerate: boolean;
}) {
  const regen = useRegenerateClaimKey();
  const confirm = useConfirm();
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // The detail-fetch path serves this from the admin endpoint, so
  // claim_key is expected to be present. Guard anyway — if a
  // future surface re-uses the admin Device shape but is fetched
  // through a path that omits the key, we don't want to crash.
  if (!claimKey) {
    return null;
  }

  async function onCopy() {
    try {
      await copyToClipboard(claimKey!);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      setError("Could not copy to clipboard.");
    }
  }

  async function onRegenerate() {
    setError(null);
    const ok = await confirm({
      title: "Regenerate claim key?",
      body: "The current key stops working immediately. Anyone holding the old key (legitimate or otherwise) will need the new value to claim this device.",
      confirmLabel: "Regenerate",
      cancelLabel: "Keep current key",
      tone: "danger",
    });
    if (!ok) return;
    try {
      await regen.mutateAsync(deviceID);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not regenerate.");
        return;
      }
      setError("Could not regenerate. Network error?");
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Claim key</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          End users submit this key from <span className="font-mono">My devices → Claim a device</span> to
          claim ownership. Treat it as a possession credential — anyone with the key plus
          membership in this device's organization can submit a claim.
        </p>
      </CardHeader>
      <CardBody>
        <div className="flex flex-wrap items-center gap-3">
          <code className="rounded-md border border-slate-200 bg-slate-50 px-3 py-2 font-mono text-sm dark:border-slate-800 dark:bg-slate-900">
            {claimKey}
          </code>
          <Button size="sm" variant="ghost" onClick={() => void onCopy()}>
            {copied ? "Copied" : "Copy"}
          </Button>
          {canRegenerate ? (
            <Button size="sm" variant="secondary" onClick={() => void onRegenerate()} disabled={regen.isPending}>
              {regen.isPending ? "Regenerating…" : "Regenerate"}
            </Button>
          ) : null}
        </div>
        {error ? <div className="mt-2 text-xs text-red-600">{error}</div> : null}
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

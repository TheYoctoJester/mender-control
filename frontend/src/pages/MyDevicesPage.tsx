import { useState } from "react";
import { Link } from "react-router-dom";
import { useListMyDevices } from "../lib/queries/myDevices";
import { useCancelMyClaim, useCreateClaimByKey, useMyClaims } from "../lib/queries/claims";
import { useMyOrganizations } from "../lib/queries/organizations";
import { useMyGroups } from "../lib/queries/groups";
import { useAuth } from "../lib/auth/hooks";
import { isAdminLike } from "../lib/auth/routes";
import { ApiError } from "../lib/api/client";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { useDebouncedValue } from "../lib/ui/useDebouncedValue";
import { useUrlFilter } from "../lib/ui/useUrlFilter";
import type { DeviceClaim, DeviceStatus, GroupRef } from "../lib/api/types";
import { formatTimestamp } from "../lib/format";

const statusTone = {
  accepted: "success",
  pending: "warning",
  preauthorized: "neutral",
  rejected: "danger",
  noauth: "danger",
} as const;

export function MyDevicesPage() {
  const { user, adminOrganizationIDs } = useAuth();
  const [search, setSearch] = useState("");
  // URL-backed so the dashboard's drill-down arrives pre-filtered.
  const [status, setStatus] = useUrlFilter<DeviceStatus | "">("status");
  const [deviceType, setDeviceType] = useUrlFilter<string>("device_type");
  const [groupID, setGroupID] = useUrlFilter<string>("group_id");
  // Debounce so each keystroke doesn't fire a fetch.
  const debouncedSearch = useDebouncedValue(search);
  const debouncedDeviceType = useDebouncedValue(deviceType);

  const myGroups = useMyGroups();
  const { data, isLoading, isError, error } = useListMyDevices({
    q: debouncedSearch || undefined,
    status: status || undefined,
    device_type: debouncedDeviceType || undefined,
    group_id: groupID || undefined,
    page_size: 50,
  });

  // An admin previewing /me/devices — platform_admin or org_admin.
  // Both roles see the "use Impersonate" hint in the empty state
  // and have the claim-by-key affordance hidden (admins assign
  // ownership directly).
  const isAdminPreview = isAdminLike({ role: user?.role, adminOrganizationIDs });

  const [claimByKeyOpen, setClaimByKeyOpen] = useState(false);

  const emptyMessage = isAdminPreview
    ? "No devices visible. To preview a real user's view, use Impersonate user from the header dropdown."
    : "No devices assigned to you yet. Have a new device? Click \"Claim a device\" and enter its key.";

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <div className="flex items-start justify-between gap-4">
            <div>
              <CardTitle>My devices</CardTitle>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Devices assigned to you. Refresh cadence is set by your admin.
              </p>
            </div>
            {!isAdminPreview ? (
              <Button onClick={() => setClaimByKeyOpen(true)}>Claim a device</Button>
            ) : null}
          </div>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[16rem] flex-1">
              <Field label="Search" htmlFor="md-search">
                <Input
                  id="md-search"
                  placeholder="hostname, mac, artifact…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </Field>
            </div>
            <div className="w-44">
              <Field label="Status" htmlFor="md-status">
                <Select
                  id="md-status"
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
              <Field label="Device type" htmlFor="md-type">
                <Input
                  id="md-type"
                  placeholder="raspberrypi4"
                  value={deviceType}
                  onChange={(e) => setDeviceType(e.target.value)}
                />
              </Field>
            </div>
            <div className="w-56">
              <Field label="Group" htmlFor="md-group">
                <Select
                  id="md-group"
                  value={groupID}
                  onChange={(e) => setGroupID(e.target.value)}
                >
                  <option value="">Any</option>
                  {(myGroups.data?.items ?? []).map((g) => (
                    <option key={g.id} value={g.id}>
                      {g.name}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
          </div>
        </CardBody>
      </Card>

      {!isAdminPreview ? <PendingClaimsCard /> : null}

      {/* Orientation panel: surfaces only on first sign-in (no
          devices yet, not an admin previewing the end-user view). */}
      {!isLoading && !isError && !data?.items.length && !isAdminPreview ? (
        <Card>
          <CardBody>
            <div className="flex flex-col gap-2 text-sm text-slate-700 dark:text-slate-200">
              <p className="font-medium">Welcome.</p>
              <p>
                This is your fleet portal. To bring a device under your account, look up its
                claim key (printed on the device, or provided to you by your administrator),
                then click <span className="font-medium">Claim a device</span> above.
              </p>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Released software is browsable under{" "}
                <Link to="/me/channels" className="underline">
                  Releases
                </Link>
                . Your admin curates what you see there.
              </p>
            </div>
          </CardBody>
        </Card>
      ) : null}

      <Card>
        <CardBody className="p-0">
          {isLoading ? (
            <StatePanel kind="loading" />
          ) : isError ? (
            <StatePanel kind="error" error={error} message="Failed to load devices." />
          ) : !data?.items.length ? (
            <StatePanel kind="empty" message={emptyMessage} />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Device</Th>
                    <Th>Status</Th>
                    <Th>Type</Th>
                    <Th>Groups</Th>
                    <Th>Artifact</Th>
                    <Th>Last seen</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {data.items.map((d) => (
                    <tr
                      key={d.id}
                      className="hover:bg-slate-50 dark:hover:bg-slate-900"
                    >
                      <Td>
                        <Link
                          to={`/me/devices/${d.id}`}
                          className="block font-mono text-xs text-slate-700 hover:text-slate-900 hover:underline dark:text-slate-300 dark:hover:text-slate-100"
                        >
                          {d.id.slice(0, 8)}…
                        </Link>
                        {d.name ? <div className="text-xs text-slate-500">{d.name}</div> : null}
                      </Td>
                      <Td>
                        <Pill tone={statusTone[d.status] ?? "neutral"}>{d.status}</Pill>
                      </Td>
                      <Td>{d.device_type || "—"}</Td>
                      <Td>
                        <DeviceGroupPills groups={d.groups} />
                      </Td>
                      <Td>{d.installed_artifact || "—"}</Td>
                      <Td>
                        <span className="font-mono text-xs">{formatTimestamp(d.last_seen_at)}</span>
                      </Td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>
      <ClaimByKeyDialog open={claimByKeyOpen} onClose={() => setClaimByKeyOpen(false)} />
    </div>
  );
}

function ClaimByKeyDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const create = useCreateClaimByKey();
  const myOrgs = useMyOrganizations();
  const orgItems = myOrgs.data?.items ?? [];
  const showOrgPicker = orgItems.length > 1;
  const [key, setKey] = useState("");
  const [note, setNote] = useState("");
  const [orgID, setOrgID] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [submitted, setSubmitted] = useState(false);

  async function onSubmit() {
    setError(null);
    const trimmed = key.trim();
    if (trimmed.length < 4) {
      setError("Enter the full claim key from your device.");
      return;
    }
    if (showOrgPicker && !orgID) {
      setError(
        "Pick which organization to place this device in if your admin accepts.",
      );
      return;
    }
    try {
      await create.mutateAsync({
        key: trimmed,
        note: note || undefined,
        organization_id: orgID || undefined,
      });
      setSubmitted(true);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not submit claim.");
        return;
      }
      setError("Could not submit claim. Network error?");
    }
  }

  function reset() {
    setKey("");
    setNote("");
    setOrgID("");
    setError(null);
    setSubmitted(false);
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) {
          reset();
          onClose();
        }
      }}
      title="Claim a device"
      description="Enter the claim key for the device you want to add to your account. Your administrator will see your claim and accept or reject it."
    >
      {submitted ? (
        <div className="flex flex-col gap-3">
          <div className="rounded-md border border-emerald-300 bg-emerald-50 p-3 text-sm text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-200">
            Claim submitted. Your administrator will review it; the device will appear in
            your list once accepted.
          </div>
          <div className="flex items-center justify-end gap-2 pt-1">
            <Button
              variant="secondary"
              onClick={() => {
                reset();
              }}
            >
              Claim another
            </Button>
            <Button
              onClick={() => {
                reset();
                onClose();
              }}
            >
              Done
            </Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <Field label="Claim key" htmlFor="ck-key">
            <Input
              id="ck-key"
              placeholder="e.g. 7ec4e5e2"
              autoFocus
              value={key}
              onChange={(e) => setKey(e.target.value)}
            />
          </Field>
          {showOrgPicker ? (
            <Field label="Organization" htmlFor="ck-org">
              <Select
                id="ck-org"
                value={orgID}
                onChange={(e) => setOrgID(e.target.value)}
              >
                <option value="">Select an organization…</option>
                {orgItems.map((o) => (
                  <option key={o.organization_id} value={o.organization_id}>
                    {o.name}
                  </option>
                ))}
              </Select>
              <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                If the device hasn't been placed yet, this is the organization it
                will join when your admin accepts. Otherwise it has no effect.
              </p>
            </Field>
          ) : null}
          <Field label="Note (optional)" htmlFor="ck-note">
            <Textarea
              id="ck-note"
              rows={3}
              value={note}
              onChange={(e) => setNote(e.target.value)}
              placeholder="Anything the admin should know? (visible to your admin)"
            />
          </Field>
          {error ? (
            <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {error}
            </div>
          ) : null}
          <div className="flex items-center justify-end gap-2 pt-1">
            <Button type="button" variant="secondary" onClick={onClose}>
              Cancel
            </Button>
            <Button onClick={() => void onSubmit()} disabled={create.isPending}>
              {create.isPending ? "Submitting…" : "Submit"}
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  );
}

// PendingClaimsCard surfaces the caller's submitted-but-not-yet-
// resolved claims. /me/devices is owner-only after the by-key
// rework, so without this card a freshly submitted claim would
// be invisible until the admin accepts. Card is hidden when
// there are no pending rows so it doesn't add chrome to the
// common case.
// DeviceGroupPills renders the device's group memberships as a
// horizontal row of neutral pills. Empty list collapses to an em
// dash so the column reads cleanly when the device isn't in any
// group. The pills are read-only — end users navigate to /groups
// or filter via the Group dropdown rather than mutating from here.
function DeviceGroupPills({ groups }: { groups: GroupRef[] }) {
  if (!groups || groups.length === 0) {
    return <span className="text-xs text-slate-400">—</span>;
  }
  return (
    <div className="flex flex-wrap gap-1">
      {groups.map((g) => (
        <span
          key={g.id}
          className="inline-flex items-center rounded-md border border-slate-200 bg-slate-50 px-1.5 py-0.5 text-xs text-slate-600 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-300"
        >
          {g.name}
        </span>
      ))}
    </div>
  );
}

function PendingClaimsCard() {
  const myClaims = useMyClaims({});
  const pending = (myClaims.data?.items ?? []).filter((c) => c.status === "pending");
  if (pending.length === 0) return null;
  return (
    <Card>
      <CardHeader>
        <CardTitle>Pending claims</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Your administrator will review each claim and accept or reject it. Accepted
          devices show up in the list below.
        </p>
      </CardHeader>
      <CardBody className="p-0">
        <ul className="divide-y divide-slate-100 dark:divide-slate-800">
          {pending.map((c) => (
            <PendingClaimRow key={c.id} claim={c} />
          ))}
        </ul>
      </CardBody>
    </Card>
  );
}

function PendingClaimRow({ claim }: { claim: DeviceClaim }) {
  const cancel = useCancelMyClaim();
  const confirm = useConfirm();
  const [error, setError] = useState<string | null>(null);
  async function onCancel() {
    const ok = await confirm({
      title: "Cancel claim?",
      body: "Your admin will no longer see this claim. You can re-submit the key later if you change your mind.",
      confirmLabel: "Cancel claim",
      cancelLabel: "Keep claim",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await cancel.mutateAsync(claim.id);
    } catch (err) {
      setError((err as Error).message ?? "Could not cancel.");
    }
  }
  return (
    <li className="px-4 py-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="min-w-0 flex-1">
          <div className="flex items-center gap-2">
            <Pill tone="warning">pending</Pill>
            <span className="font-mono text-xs text-slate-700 dark:text-slate-300">
              {claim.device_id.slice(0, 8)}…
            </span>
            <span className="text-xs text-slate-500 dark:text-slate-400">
              submitted {formatTimestamp(claim.created_at)}
            </span>
          </div>
          {claim.note ? (
            <div className="mt-1 text-xs text-slate-500 dark:text-slate-400">
              Note: {claim.note}
            </div>
          ) : null}
          {error ? <div className="mt-1 text-xs text-red-600">{error}</div> : null}
        </div>
        <Button size="sm" variant="ghost" onClick={() => void onCancel()} disabled={cancel.isPending}>
          Cancel claim
        </Button>
      </div>
    </li>
  );
}

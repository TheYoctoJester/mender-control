import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useListMyDevices } from "../lib/queries/myDevices";
import { useCancelMyClaim, useCreateClaim, useMyClaims } from "../lib/queries/claims";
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
import type { DeviceListItem, DeviceStatus } from "../lib/api/types";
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
  const [status, setStatus] = useState<DeviceStatus | "">("");
  const [deviceType, setDeviceType] = useState("");
  // Debounce so each keystroke doesn't fire a fetch.
  const debouncedSearch = useDebouncedValue(search);
  const debouncedDeviceType = useDebouncedValue(deviceType);

  const { data, isLoading, isError, error } = useListMyDevices({
    q: debouncedSearch || undefined,
    status: status || undefined,
    device_type: debouncedDeviceType || undefined,
    page_size: 50,
  });

  // An admin previewing /me/devices — platform_admin or org_admin.
  // Both roles see the "use Impersonate" hint in the empty state
  // and have their Claim affordance suppressed (admins assign
  // ownership directly; the claim flow is end-user-only).
  const isAdminPreview = isAdminLike({ role: user?.role, adminOrganizationIDs });

  // Pending-claim feed for pill rendering. Backed by /me/claims;
  // the claim mutations invalidate this key automatically.
  const myClaims = useMyClaims({});
  const pendingByDevice = useMemo(() => {
    const map = new Map<string, string>(); // device_id → claim_id
    for (const c of myClaims.data?.items ?? []) {
      if (c.status === "pending") map.set(c.device_id, c.id);
    }
    return map;
  }, [myClaims.data?.items]);

  const [claimTarget, setClaimTarget] = useState<DeviceListItem | null>(null);

  // Admins can own devices too, so the empty state isn't a "wrong
  // role" hint anymore — it's just "you don't have any". The
  // admin-preview banner higher up explains the data scope.
  //
  // Slice 11: this list also includes unassigned devices in any
  // organization the caller is a member of. The "Owner" column
  // visually distinguishes the two.
  const emptyMessage = isAdminPreview
    ? "No devices visible. To preview a real user's view, use Impersonate user from the header dropdown."
    : "No devices visible yet. You'll see devices assigned to you, plus any unassigned devices in your organization. Contact your admin if you expect to see something here.";

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>My devices</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Devices assigned to you. Refresh cadence is set by your admin.
          </p>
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
          </div>
        </CardBody>
      </Card>

      {/* Orientation panel: surfaces only on first sign-in (no
          devices yet, not an admin previewing the end-user view).
          Without it, a new end user lands on a bare empty state
          and has no signal that the portal is doing anything for
          them — a recurring "looks empty, is it broken?" question
          on demos. */}
      {!isLoading && !isError && !data?.items.length && !isAdminPreview ? (
        <Card>
          <CardBody>
            <div className="flex flex-col gap-2 text-sm text-slate-700 dark:text-slate-200">
              <p className="font-medium">Welcome.</p>
              <p>
                This is your fleet portal. Once your admin assigns one of the organization's
                devices to you, it shows up here — you can then view its status, browse
                releases your admin has made available to you, and start a deployment.
              </p>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Don't see a device you expect? Ask your admin to assign it to you, or visit{" "}
                <Link to="/me/channels" className="underline">
                  Releases
                </Link>{" "}
                to see what's available — claiming an unassigned device is also possible
                from the list below.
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
                    <Th>Artifact</Th>
                    <Th>Owner</Th>
                    <Th>Last seen</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {data.items.map((d) => {
                    const ownedByMe = d.active_owner_id === user?.id;
                    const hasPendingClaim = pendingByDevice.has(d.id);
                    const canClaim =
                      !d.active_owner_id && !hasPendingClaim && !isAdminPreview;
                    return (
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
                        <Td>{d.installed_artifact || "—"}</Td>
                        <Td>
                          {ownedByMe ? (
                            <Pill tone="success">you</Pill>
                          ) : hasPendingClaim ? (
                            <Pill tone="warning">claim pending</Pill>
                          ) : !d.active_owner_id ? (
                            <Pill tone="neutral">unassigned</Pill>
                          ) : (
                            <span
                              className="text-xs text-slate-500 dark:text-slate-400"
                              title="Another member of your organization owns this device. Ask your admin if you need access."
                            >
                              another user
                            </span>
                          )}
                        </Td>
                        <Td>
                          <span className="font-mono text-xs">{formatTimestamp(d.last_seen_at)}</span>
                        </Td>
                        <Td>
                          <div className="flex items-center justify-end gap-2">
                            {canClaim ? (
                              <Button
                                size="sm"
                                variant="primary"
                                onClick={() => setClaimTarget(d)}
                              >
                                Claim
                              </Button>
                            ) : null}
                            {hasPendingClaim ? <CancelClaimButton deviceID={d.id} /> : null}
                          </div>
                        </Td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>
      <ClaimDialog
        device={claimTarget}
        onClose={() => setClaimTarget(null)}
      />
    </div>
  );
}

function CancelClaimButton({ deviceID }: { deviceID: string }) {
  const cancel = useCancelMyClaim();
  const confirm = useConfirm();
  const [error, setError] = useState<string | null>(null);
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
  return (
    <>
      <Button size="sm" variant="ghost" onClick={() => void onCancel()} disabled={cancel.isPending}>
        Cancel claim
      </Button>
      {error ? <span className="text-xs text-red-600">{error}</span> : null}
    </>
  );
}

function ClaimDialog({
  device,
  onClose,
}: {
  device: DeviceListItem | null;
  onClose: () => void;
}) {
  const create = useCreateClaim();
  const [note, setNote] = useState("");
  const [error, setError] = useState<string | null>(null);

  async function onSubmit() {
    if (!device) return;
    setError(null);
    try {
      await create.mutateAsync({ deviceID: device.id, body: { note } });
      setNote("");
      onClose();
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not claim.");
        return;
      }
      setError("Could not claim. Network error?");
    }
  }

  return (
    <Dialog
      open={device != null}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="Claim device"
      description={
        device
          ? `${device.id.slice(0, 8)}…${device.name ? ` (${device.name})` : ""} — your organization admin will see your claim and can accept or reject it.`
          : ""
      }
    >
      <div className="flex flex-col gap-3">
        <Field label="Note (optional)" htmlFor="cl-note">
          <Textarea
            id="cl-note"
            rows={3}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Why do you want this device? (visible to your admin)"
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
            {create.isPending ? "Claiming…" : "Claim"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}


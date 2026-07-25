import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  groupKeys,
  useAddDeviceToGroup,
  useGetGroup,
  useListGroupDevices,
  useRemoveDeviceFromGroup,
  useUpdateGroup,
} from "../lib/queries/groups";
import { useListDevices } from "../lib/queries/devices";
import { useListListings } from "../lib/queries/channels";
import { useListMyListings } from "../lib/queries/myListings";
import { useAuth } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { ImageUploader } from "../lib/ui/ImageUploader";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type { DeviceListItem, Listing } from "../lib/api/types";

// GroupDetailPage shows one group's metadata + its device list,
// with add/remove controls visible only to admins of the group's
// org (or platform admins). Regular members get a read-only view.
export function GroupDetailPage() {
  const { id } = useParams<{ id: string }>();
  const detail = useGetGroup(id);
  const { can } = useAuth();
  const update = useUpdateGroup();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (detail.data) {
      setName(detail.data.name);
      setDescription(detail.data.description);
    }
  }, [detail.data?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  if (detail.isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (detail.isError || !detail.data) {
    return <StatePanel kind="error" error={detail.error} message="Failed to load group." />;
  }

  const g = detail.data;
  // Each control gates on its own capability rather than one "admin"
  // proxy: metadata/image edits need group:edit, device add/remove
  // needs group:assign-device, and deploy-from-group needs
  // device:deploy — matching what the backend actually enforces.
  const canEditGroup = can(Cap.GroupEdit, g.organization_id);
  const canAssignDevices = can(Cap.GroupAssignDevice, g.organization_id);
  const canDeploy = can(Cap.DeviceDeploy, g.organization_id);

  async function onSaveMeta() {
    setSaveError(null);
    try {
      await update.mutateAsync({ id: g.id, body: { name, description } });
    } catch (err) {
      if (err instanceof ApiError) {
        setSaveError(err.message || "Could not save.");
        return;
      }
      setSaveError("Could not save. Network error?");
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="text-xs">
        <Link to="/groups" className="text-slate-500 hover:underline dark:text-slate-400">
          ← All groups
        </Link>
      </div>
      <Card>
        <CardHeader>
          <CardTitle>{g.name}</CardTitle>
        </CardHeader>
        <CardBody>
          {canEditGroup ? (
            <GroupImageCard groupID={g.id} currentUrl={g.image_url} />
          ) : null}
          <Field label="Name" htmlFor="gd-name">
            <Input
              id="gd-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              disabled={!canEditGroup}
            />
          </Field>
          <Field label="Description" htmlFor="gd-desc">
            <Textarea
              id="gd-desc"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              disabled={!canEditGroup}
            />
          </Field>
          {saveError ? (
            <div className="mt-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {saveError}
            </div>
          ) : null}
          {canEditGroup ? (
            <div className="mt-3 flex justify-end">
              <Button onClick={() => void onSaveMeta()} disabled={update.isPending}>
                {update.isPending ? "Saving…" : "Save"}
              </Button>
            </div>
          ) : null}
        </CardBody>
      </Card>

      <DevicesCard groupID={g.id} orgID={g.organization_id} canManage={canAssignDevices} />

      {canDeploy ? <DeployCard groupID={g.id} /> : null}
    </div>
  );
}

// DeployCard is the slice's deploy-from-group shortcut. It fetches
// the group's current device set and the listings the caller can
// see, intersects on device_types so the admin only sees real
// candidates, and hands off to DeployDialog with the group's
// devices pre-selected. The actual deployment uses the existing
// /api/v1/deployments endpoint — no new backend surface.
function DeployCard({ groupID }: { groupID: string }) {
  const devices = useListGroupDevices(groupID);
  const { user } = useAuth();
  const isPlatformAdmin = user?.role === "platform_admin";
  // Platform admins read /listings; org admins read /me/listings
  // (which is gated by the channels their orgs are subscribed to).
  // A handful of org admins won't have any visible listings if
  // their orgs haven't been subscribed to a channel; the empty
  // state copy spells that out.
  const adminListings = useListListings({ page_size: 200 });
  const myListings = useListMyListings({ page_size: 200 });
  const listingsQuery = isPlatformAdmin ? adminListings : myListings;
  const allListings = listingsQuery.data?.items ?? [];

  const groupDeviceTypes = useMemo(() => {
    const out = new Set<string>();
    for (const d of devices.data?.items ?? []) {
      if (d.device_type) out.add(d.device_type);
    }
    return out;
  }, [devices.data?.items]);

  const compatibleListings = useMemo(() => {
    if (groupDeviceTypes.size === 0) return [];
    return allListings.filter((l) => l.device_types.some((t) => groupDeviceTypes.has(t)));
  }, [allListings, groupDeviceTypes]);

  const [deployTarget, setDeployTarget] = useState<Listing | null>(null);
  const preselected = useMemo(
    () => (devices.data?.items ?? []).map((d) => d.id),
    [devices.data?.items],
  );

  const deviceCount = devices.data?.items.length ?? 0;

  return (
    <Card>
      <CardHeader>
        <CardTitle>Deploy a listing to this group</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Picks the current {deviceCount} device{deviceCount === 1 ? "" : "s"} as
          the rollout target. You can still adjust the selection in the next
          dialog.
        </p>
      </CardHeader>
      <CardBody className="p-0">
        {listingsQuery.isLoading ? (
          <StatePanel kind="loading" />
        ) : deviceCount === 0 ? (
          <StatePanel
            kind="empty"
            message="Add at least one device to the group before deploying."
          />
        ) : compatibleListings.length === 0 ? (
          <StatePanel
            kind="empty"
            message={
              isPlatformAdmin
                ? "No listings match any device type in this group. Create one under Listings first."
                : "No subscribed listings match any device type in this group. Ask a platform admin to subscribe your organization to a relevant channel."
            }
          />
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {compatibleListings.map((l) => (
              <li
                key={l.id}
                className="flex flex-wrap items-center justify-between gap-3 px-4 py-3"
              >
                <div className="min-w-0">
                  <div className="text-sm font-medium text-slate-700 dark:text-slate-200">
                    {l.name}
                  </div>
                  <div className="text-xs text-slate-500 dark:text-slate-400">
                    <code className="font-mono">{l.mender_release_name}</code>
                    {" · "}
                    {l.device_types.join(", ")}
                  </div>
                </div>
                <Button size="sm" onClick={() => setDeployTarget(l)}>
                  Deploy
                </Button>
              </li>
            ))}
          </ul>
        )}
      </CardBody>
      <DeployDialog
        open={!!deployTarget}
        onClose={() => setDeployTarget(null)}
        release={deployTarget}
        preselectedDeviceIDs={preselected}
      />
    </Card>
  );
}

function GroupImageCard({ groupID, currentUrl }: { groupID: string; currentUrl: string | null }) {
  const qc = useQueryClient();
  return (
    <div className="mb-3">
      <ImageUploader
        label="Image"
        endpoint={`/api/v1/groups/${groupID}/image`}
        currentUrl={currentUrl}
        maxEdgeHint={512}
        onChange={() => {
          void qc.invalidateQueries({ queryKey: groupKeys.byId(groupID) });
          void qc.invalidateQueries({ queryKey: groupKeys.all });
        }}
      />
    </div>
  );
}

function DevicesCard({
  groupID,
  orgID,
  canManage,
}: {
  groupID: string;
  orgID: string;
  canManage: boolean;
}) {
  const devices = useListGroupDevices(groupID);
  // List devices in the same org so the picker only offers
  // candidates the server will accept.
  const candidatePool = useListDevices({
    organization_id: orgID,
    page_size: 200,
  });
  const add = useAddDeviceToGroup();
  const remove = useRemoveDeviceFromGroup();
  const confirm = useConfirm();
  const [pickerOpen, setPickerOpen] = useState(false);
  const [selectedDevice, setSelectedDevice] = useState("");
  const [error, setError] = useState<string | null>(null);

  const candidates = useMemo(() => {
    const have = new Set((devices.data?.items ?? []).map((d: DeviceListItem) => d.id));
    return (candidatePool.data?.items ?? []).filter((d: DeviceListItem) => !have.has(d.id));
  }, [devices.data?.items, candidatePool.data?.items]);

  async function onAdd() {
    if (!selectedDevice) return;
    setError(null);
    try {
      await add.mutateAsync({ groupID, deviceID: selectedDevice });
      setSelectedDevice("");
      setPickerOpen(false);
    } catch (err) {
      if (err instanceof ApiError && err.status === 422) {
        setError("That device isn't in this group's organization.");
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        setError("That device is already in this group.");
        return;
      }
      setError((err as Error).message ?? "Could not add device.");
    }
  }

  async function onRemove(deviceID: string, name: string) {
    const ok = await confirm({
      title: "Remove device from group?",
      body: (
        <>
          Remove <code className="font-mono">{name}</code> from this group?
          The device itself stays in the organization.
        </>
      ),
      confirmLabel: "Remove",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await remove.mutateAsync({ groupID, deviceID });
    } catch (err) {
      setError((err as Error).message ?? "Could not remove.");
    }
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Devices</CardTitle>
          {canManage && !pickerOpen ? (
            <Button size="sm" onClick={() => setPickerOpen(true)} disabled={!candidates.length}>
              {candidates.length ? "Add device" : "No more devices to add"}
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardBody>
        {canManage && pickerOpen ? (
          <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border border-slate-200 p-3 dark:border-slate-800">
            <div className="flex-1 min-w-[20rem]">
              <Field label="Device" htmlFor="gp-device">
                <Select
                  id="gp-device"
                  value={selectedDevice}
                  onChange={(e) => setSelectedDevice(e.target.value)}
                >
                  <option value="">Select a device…</option>
                  {candidates.map((d) => (
                    <option key={d.id} value={d.id}>
                      {d.name || d.id} ({d.device_type})
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Button onClick={() => void onAdd()} disabled={!selectedDevice || add.isPending}>
              {add.isPending ? "Adding…" : "Add"}
            </Button>
            <Button
              variant="secondary"
              onClick={() => {
                setPickerOpen(false);
                setSelectedDevice("");
                setError(null);
              }}
            >
              Cancel
            </Button>
          </div>
        ) : null}
        {error ? (
          <div className="mb-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        {devices.isLoading ? (
          <StatePanel kind="loading" />
        ) : devices.isError ? (
          <StatePanel kind="error" error={devices.error} message="Failed to load devices." />
        ) : !devices.data?.items.length ? (
          <StatePanel
            kind="empty"
            message={canManage ? "No devices in this group yet. Click Add device above." : "No devices in this group yet."}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
              <thead className="bg-slate-50 dark:bg-slate-950">
                <tr>
                  <Th>Name</Th>
                  <Th>Type</Th>
                  <Th>Status</Th>
                  <Th>Last seen</Th>
                  <Th>{" "}</Th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {devices.data.items.map((d: DeviceListItem) => (
                  <tr key={d.id} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                    <Td>
                      <Link
                        to={`/devices/${d.id}`}
                        className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
                      >
                        {d.name || d.id}
                      </Link>
                    </Td>
                    <Td>
                      <span className="font-mono text-xs">{d.device_type}</span>
                    </Td>
                    <Td>
                      <span className="text-xs">{d.status}</span>
                    </Td>
                    <Td>
                      <span className="font-mono text-xs">
                        {d.last_seen_at ? formatTimestamp(d.last_seen_at) : "—"}
                      </span>
                    </Td>
                    <Td>
                      {canManage ? (
                        <div className="flex items-center justify-end gap-2">
                          <Button
                            size="sm"
                            variant="ghost"
                            onClick={() => void onRemove(d.id, d.name || d.id)}
                          >
                            Remove
                          </Button>
                        </div>
                      ) : null}
                    </Td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardBody>
    </Card>
  );
}

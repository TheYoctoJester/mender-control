import { useState } from "react";
import { Link } from "react-router-dom";
import { useListMyDevices } from "../lib/queries/myDevices";
import { useAuth } from "../lib/auth/hooks";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input, Select } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import type { DeviceStatus } from "../lib/api/types";
import { formatTimestamp } from "../lib/format";

const statusTone = {
  accepted: "success",
  pending: "warning",
  preauthorized: "neutral",
  rejected: "danger",
  noauth: "danger",
} as const;

export function MyDevicesPage() {
  const { user } = useAuth();
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<DeviceStatus | "">("");
  const [deviceType, setDeviceType] = useState("");

  const { data, isLoading, isError, error } = useListMyDevices({
    q: search || undefined,
    status: status || undefined,
    device_type: deviceType || undefined,
    page_size: 50,
  });

  const isAdminPreview = user?.role === "platform_admin";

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
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {data.items.map((d) => {
                    const ownedByMe = d.active_owner_id === user?.id;
                    return (
                      <tr
                        key={d.id}
                        className="cursor-pointer hover:bg-slate-50 dark:hover:bg-slate-900"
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
                          ) : !d.active_owner_id ? (
                            <Pill tone="neutral">unassigned</Pill>
                          ) : (
                            <span className="text-xs text-slate-400">other</span>
                          )}
                        </Td>
                        <Td>
                          <span className="font-mono text-xs">{formatTimestamp(d.last_seen_at)}</span>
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
    </div>
  );
}


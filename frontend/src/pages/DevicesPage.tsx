import { useState } from "react";
import { useListDevices } from "../lib/queries/devices";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input, Select } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import type { DeviceStatus } from "../lib/api/types";
import { formatTimestamp } from "../lib/format";

const statusTone = {
  accepted: "success",
  pending: "warning",
  preauthorized: "neutral",
  rejected: "danger",
  noauth: "danger",
} as const;

export function DevicesPage() {
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState<DeviceStatus | "">("");
  const [deviceType, setDeviceType] = useState("");

  const { data, isLoading, isError, error } = useListDevices({
    q: search || undefined,
    status: status || undefined,
    device_type: deviceType || undefined,
    page_size: 50,
  });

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
          {isLoading ? (
            <div className="p-8 text-center text-sm text-slate-500">Loading…</div>
          ) : isError ? (
            <div className="p-8 text-center text-sm text-red-600">
              {(error as Error)?.message ?? "Failed to load devices."}
            </div>
          ) : !data?.items.length ? (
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
                    <Th>Last seen</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {data.items.map((d) => (
                    <tr key={d.id} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                      <Td>
                        <div className="font-mono text-xs text-slate-700 dark:text-slate-300">
                          {d.id.slice(0, 8)}…
                        </div>
                        {d.name ? (
                          <div className="text-xs text-slate-500">{d.name}</div>
                        ) : null}
                      </Td>
                      <Td>
                        <Pill tone={statusTone[d.status] ?? "neutral"}>{d.status}</Pill>
                      </Td>
                      <Td>{d.device_type || "—"}</Td>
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
    </div>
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

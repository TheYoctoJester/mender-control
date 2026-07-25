import { useState } from "react";
import { Link } from "react-router-dom";
import { useListDeployments } from "../lib/queries/deployments";
import { useBranding } from "../lib/queries/branding";
import { useCurrentOrg } from "../lib/org/context";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Select } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { formatTimestamp } from "../lib/format";
import type { DeploymentStatus } from "../lib/api/types";

const statusTone: Record<DeploymentStatus, "neutral" | "success" | "warning" | "danger"> = {
  pending: "neutral",
  in_progress: "warning",
  finished: "success",
  failed: "danger",
  partial_failure: "warning",
  aborted: "neutral",
};

export function DeploymentsPage() {
  const [status, setStatus] = useState<DeploymentStatus | "">("");
  const { branding } = useBranding();
  const { currentOrgID } = useCurrentOrg();
  const list = useListDeployments({
    status: status || undefined,
    organization_id: currentOrgID || undefined,
    page_size: 50,
  });
  // Admin can rename or clear the product name; the description copy
  // tracks branding so a renamed deployment doesn't claim to be from
  // "Mender Control" when the admin called it something else.
  const productName = branding.product_name || "Mender";

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Deployments</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Rollouts initiated through {productName}. Status updates polled from Mender Server.
          </p>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-end gap-3">
            <div className="w-44">
              <Field label="Status" htmlFor="dl-status">
                <Select
                  id="dl-status"
                  value={status}
                  onChange={(e) => setStatus(e.target.value as DeploymentStatus | "")}
                >
                  <option value="">Any</option>
                  <option value="pending">Pending</option>
                  <option value="in_progress">In progress</option>
                  <option value="finished">Finished</option>
                  <option value="failed">Failed</option>
                  <option value="partial_failure">Partial failure</option>
                  <option value="aborted">Aborted</option>
                </Select>
              </Field>
            </div>
          </div>
        </CardBody>
      </Card>

      <Card>
        <CardBody className="p-0">
          {list.isLoading ? (
            <StatePanel kind="loading" />
          ) : list.isError ? (
            <StatePanel kind="error" error={list.error} message="Failed to load deployments." />
          ) : !list.data?.items.length ? (
            <StatePanel kind="empty" message="No deployments yet. Open the Channel page and click Deploy on a release." />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Name</Th>
                    <Th>Status</Th>
                    <Th>Progress</Th>
                    <Th>Devices</Th>
                    <Th>Started</Th>
                    <Th>Finished</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((d) => (
                    <tr key={d.id} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                      <Td>
                        <Link
                          to={`/deployments/${d.id}`}
                          className="text-sm text-slate-700 hover:underline dark:text-slate-200"
                        >
                          {d.name}
                        </Link>
                      </Td>
                      <Td>
                        <Pill tone={statusTone[d.status] ?? "neutral"}>{d.status}</Pill>
                      </Td>
                      <Td>
                        <ProgressInline
                          success={d.statistics.success}
                          failed={d.statistics.failed}
                          total={d.statistics.total}
                        />
                      </Td>
                      <Td>{d.device_count}</Td>
                      <Td>
                        <span className="font-mono text-xs">
                          {formatTimestamp(d.started_at ?? d.created_at)}
                        </span>
                      </Td>
                      <Td>
                        <span className="font-mono text-xs">
                          {formatTimestamp(d.finished_at)}
                        </span>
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

function ProgressInline({
  success,
  failed,
  total,
}: {
  success: number;
  failed: number;
  total: number;
}) {
  const done = success + failed;
  const pct = total > 0 ? Math.round((done / total) * 100) : 0;
  return (
    <span className="font-mono text-xs">
      {done}/{total} ({pct}%)
    </span>
  );
}

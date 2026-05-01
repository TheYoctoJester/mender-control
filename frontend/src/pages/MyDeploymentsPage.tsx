import { Link } from "react-router-dom";
import { useListMyDeployments } from "../lib/queries/myDeployments";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Pill } from "../lib/ui/Status";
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

export function MyDeploymentsPage() {
  const list = useListMyDeployments({ page_size: 50 });

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>My deployments</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Rollouts you've started. Status updates as the worker polls Mender.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {list.isLoading ? (
            <div className="p-8 text-center text-sm text-slate-500">Loading…</div>
          ) : list.isError ? (
            <div className="p-8 text-center text-sm text-red-600">
              {(list.error as Error)?.message ?? "Failed to load deployments."}
            </div>
          ) : !list.data?.items.length ? (
            <div className="p-8 text-center text-sm text-slate-500">
              You haven't started any deployments yet. Open <em>Releases</em> and click{" "}
              <em>Deploy</em> on a release.
            </div>
          ) : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {list.data.items.map((d) => (
                <li key={d.id} className="p-4">
                  <div className="flex flex-wrap items-baseline justify-between gap-2">
                    <Link
                      to={`/me/deployments/${d.id}`}
                      className="text-sm font-semibold text-slate-900 hover:underline dark:text-slate-100"
                    >
                      {d.name}
                    </Link>
                    <Pill tone={statusTone[d.status] ?? "neutral"}>{d.status}</Pill>
                  </div>
                  <div className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                    {d.statistics.success + d.statistics.failed} of {d.statistics.total} done ·{" "}
                    started {formatTimestamp(d.started_at ?? d.created_at)}
                  </div>
                </li>
              ))}
            </ul>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

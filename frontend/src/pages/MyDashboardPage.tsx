import { Link } from "react-router-dom";
import { useMyOverview } from "../lib/queries/overview";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";
import type { DeploymentItem, OverviewDeviceCounts } from "../lib/api/types";

// MyDashboardPage is the regular-user landing page. Top-level
// picture of the devices they actively own, plus their submitted
// claims and their last few deployments. Drill-down links pre-
// filter /me/devices by status.
export function MyDashboardPage() {
  const { data, isLoading, isError, error } = useMyOverview();

  if (isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (isError || !data) {
    return <StatePanel kind="error" error={error} message="Failed to load dashboard." />;
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 md:grid-cols-2">
        <MyDevicesCard counts={data.devices} />
        <MyClaimsCard count={data.pending_claims_count} />
        <RecentDeploymentsCard items={data.recent_deployments} />
      </div>
      <p className="text-right text-xs text-slate-400 dark:text-slate-500">
        snapshot at {formatTimestamp(data.generated_at)}
      </p>
    </div>
  );
}

function MyDevicesCard({ counts }: { counts: OverviewDeviceCounts }) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>My devices</CardTitle>
          <Link
            to="/me/devices"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            all →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <BigNumber value={counts.total} label={counts.total === 1 ? "device" : "devices"} />
        <StatGrid
          rows={[
            { label: "accepted", value: counts.accepted, tone: "success", to: "/me/devices?status=accepted" },
            { label: "pending", value: counts.pending, tone: "warning", to: "/me/devices?status=pending" },
            {
              label: "preauthorized",
              value: counts.preauthorized,
              tone: "neutral",
              to: "/me/devices?status=preauthorized",
            },
            { label: "rejected", value: counts.rejected, tone: "danger", to: "/me/devices?status=rejected" },
          ]}
        />
      </CardBody>
    </Card>
  );
}

function MyClaimsCard({ count }: { count: number }) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>My claims</CardTitle>
          <Link
            to="/me/devices"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            details →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <BigNumber value={count} label={count === 1 ? "claim pending" : "claims pending"} />
        {count > 0 ? (
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Claim requests you submitted, waiting for an admin to accept.
          </p>
        ) : (
          <p className="text-xs text-slate-500 dark:text-slate-400">
            No outstanding claims. Use <em>Claim a device</em> on the My devices
            page if you have a new device.
          </p>
        )}
      </CardBody>
    </Card>
  );
}

function RecentDeploymentsCard({ items }: { items: DeploymentItem[] }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Recent deployments</CardTitle>
      </CardHeader>
      <CardBody className="p-0">
        {items.length === 0 ? (
          <p className="px-4 py-3 text-xs text-slate-500 dark:text-slate-400">
            You haven't started a deployment yet. Open a listing on the Releases
            page to deploy it to your devices.
          </p>
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {items.map((d) => (
              <li key={d.id} className="px-4 py-3">
                <div className="flex items-baseline justify-between gap-2">
                  <Link
                    to={`/me/deployments/${d.id}`}
                    className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
                  >
                    {d.name}
                  </Link>
                  <Pill tone={deploymentStatusTone(d.status)}>{d.status}</Pill>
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
  );
}

function deploymentStatusTone(status: string): "neutral" | "success" | "warning" | "danger" {
  switch (status) {
    case "finished":
      return "success";
    case "in_progress":
    case "partial_failure":
      return "warning";
    case "failed":
      return "danger";
    default:
      return "neutral";
  }
}

function BigNumber({ value, label }: { value: number; label: string }) {
  return (
    <div className="mb-3">
      <div className="text-3xl font-semibold text-slate-900 dark:text-slate-100">{value}</div>
      <div className="text-xs uppercase tracking-wide text-slate-500 dark:text-slate-400">
        {label}
      </div>
    </div>
  );
}

function StatGrid({
  rows,
}: {
  rows: {
    label: string;
    value: number;
    tone: "neutral" | "success" | "warning" | "danger";
    to?: string;
  }[];
}) {
  return (
    <ul className="flex flex-col gap-1 text-xs">
      {rows.map((r) => {
        const Pillish = <Pill tone={r.tone}>{r.value}</Pill>;
        return (
          <li key={r.label} className="flex items-center justify-between">
            {r.to ? (
              <Link
                to={r.to}
                className="text-slate-500 hover:underline dark:text-slate-400"
              >
                {r.label}
              </Link>
            ) : (
              <span className="text-slate-500 dark:text-slate-400">{r.label}</span>
            )}
            {r.to ? <Link to={r.to}>{Pillish}</Link> : Pillish}
          </li>
        );
      })}
    </ul>
  );
}

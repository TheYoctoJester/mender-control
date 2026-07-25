import { Link } from "react-router-dom";
import { useCurrentOrg } from "../lib/org/context";
import { useOrgOverview } from "../lib/queries/overview";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";
import type {
  DeploymentItem,
  OverviewDeviceCounts,
  OverviewDeviceTypeCount,
} from "../lib/api/types";

// DashboardPage is the org-admin landing page. Top-level picture
// of the fleet they manage (device counts by status + by type),
// plus the pending-claims work queue and recent deployments they
// initiated. Every count is a drill-down: clicking a status pill
// arrives at /devices with that status filter pre-applied.
export function DashboardPage() {
  const { currentOrgID } = useCurrentOrg();
  const { data, isLoading, isError, error } = useOrgOverview(currentOrgID);

  if (isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (isError || !data) {
    return <StatePanel kind="error" error={error} message="Failed to load dashboard." />;
  }

  // No fleet to show: render an honest empty state instead of zero-
  // valued cards. The message differs by cause — a specific org is
  // selected where the caller has no device visibility (e.g. an
  // auditor), versus having no device-readable org at all.
  if (data.admin_org_count === 0) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>Dashboard</CardTitle>
        </CardHeader>
        <CardBody>
          <p className="text-sm text-slate-600 dark:text-slate-300">
            {currentOrgID
              ? "You don't have device visibility in the selected organization, so there's no fleet to show here. Use the organization switcher to pick another organization, or the tabs for the access you do have here (such as the Audit log)."
              : "You don't have device visibility in any organization yet, so there is no fleet to show. Ask an administrator to grant you a role on an organization, then refresh."}
          </p>
        </CardBody>
      </Card>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-2">
        <FleetCard counts={data.devices} />
        <PendingClaimsCard count={data.pending_claims_count} />
        <DeviceTypesCard types={data.device_types} />
        <RecentDeploymentsCard items={data.recent_deployments} />
      </div>
      <p className="text-right text-xs text-slate-400 dark:text-slate-500">
        snapshot at {formatTimestamp(data.generated_at)}
        {data.admin_org_count > 1 ? ` · across ${data.admin_org_count} organizations` : null}
      </p>
    </div>
  );
}

function FleetCard({ counts }: { counts: OverviewDeviceCounts }) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>Fleet</CardTitle>
          <Link
            to="/devices"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            all →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <BigNumber value={counts.total} label="devices" />
        <StatGrid
          rows={[
            { label: "accepted", value: counts.accepted, tone: "success", to: "/devices?status=accepted" },
            { label: "pending", value: counts.pending, tone: "warning", to: "/devices?status=pending" },
            { label: "rejected", value: counts.rejected, tone: "danger", to: "/devices?status=rejected" },
            {
              label: "preauthorized",
              value: counts.preauthorized,
              tone: "neutral",
              to: "/devices?status=preauthorized",
            },
            { label: "no auth", value: counts.noauth, tone: "neutral", to: "/devices?status=noauth" },
          ]}
        />
      </CardBody>
    </Card>
  );
}

function PendingClaimsCard({ count }: { count: number }) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>Pending claims</CardTitle>
          <Link
            to="/inbox"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            inbox →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <BigNumber value={count} label={count === 1 ? "claim waiting" : "claims waiting"} />
        {count > 0 ? (
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Users have submitted device-claim requests that need your review.
          </p>
        ) : (
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Nothing waiting. Claims appear here when an org member submits one.
          </p>
        )}
      </CardBody>
    </Card>
  );
}

function DeviceTypesCard({ types }: { types: OverviewDeviceTypeCount[] }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Device types</CardTitle>
      </CardHeader>
      <CardBody>
        {types.length === 0 ? (
          <p className="text-xs text-slate-500 dark:text-slate-400">
            No device types reported yet.
          </p>
        ) : (
          <ul className="flex flex-col gap-1 text-xs">
            {types.map((t) => (
              <li key={t.device_type} className="flex items-center justify-between">
                <Link
                  to={`/devices?device_type=${encodeURIComponent(t.device_type)}`}
                  className="font-mono text-slate-700 hover:underline dark:text-slate-300"
                >
                  {t.device_type}
                </Link>
                <Pill tone="neutral">{t.count}</Pill>
              </li>
            ))}
          </ul>
        )}
      </CardBody>
    </Card>
  );
}

function RecentDeploymentsCard({ items }: { items: DeploymentItem[] }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Your recent deployments</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Most recent deployments you started.
        </p>
      </CardHeader>
      <CardBody className="p-0">
        {items.length === 0 ? (
          <p className="px-4 py-3 text-xs text-slate-500 dark:text-slate-400">
            You haven't started a deployment yet.
          </p>
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {items.map((d) => (
              <li key={d.id} className="px-4 py-3">
                <div className="flex items-baseline justify-between gap-2">
                  <Link
                    to={`/devices`}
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

// --- shared cells --------------------------------------------------------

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

import { Link } from "react-router-dom";
import { useAdminOverview } from "../lib/queries/overview";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";

// OverviewPage is the admin landing page. Aggregates fleet,
// deployment, channel, and Mender PAT state into four small
// cards. Auto-refreshes every 30s via the underlying useQuery
// refetchInterval.
export function OverviewPage() {
  const { data, isLoading, isError, error } = useAdminOverview();

  if (isLoading) {
    return <div className="p-8 text-center text-sm text-slate-500">Loading…</div>;
  }
  if (isError || !data) {
    return (
      <div className="p-8 text-center text-sm text-red-600">
        {(error as Error)?.message ?? "Failed to load overview."}
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        <FleetCard counts={data.devices} />
        <DeploymentsCard counts={data.deployments} />
        <ChannelsCard counts={data.channels} />
        <MenderCard health={data.mender} />
      </div>
      <p className="text-right text-xs text-slate-400 dark:text-slate-500">
        snapshot at {formatTimestamp(data.generated_at)}
      </p>
    </div>
  );
}

function FleetCard({ counts }: { counts: { total: number; accepted: number; pending: number; rejected: number; preauthorized: number; noauth: number } }) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>Fleet</CardTitle>
          <Link
            to="/devices"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            details →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <BigNumber value={counts.total} label="devices" />
        <StatGrid
          rows={[
            { label: "accepted", value: counts.accepted, tone: "success" },
            { label: "pending", value: counts.pending, tone: "warning" },
            { label: "rejected", value: counts.rejected, tone: "danger" },
            { label: "preauthorized", value: counts.preauthorized, tone: "neutral" },
            { label: "no auth", value: counts.noauth, tone: "neutral" },
          ]}
        />
      </CardBody>
    </Card>
  );
}

function DeploymentsCard({
  counts,
}: {
  counts: {
    total: number;
    pending: number;
    in_progress: number;
    finished: number;
    failed: number;
    partial_failure: number;
    aborted: number;
    active_in_flight: number;
  };
}) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>Deployments</CardTitle>
          <Link
            to="/deployments"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            details →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <BigNumber value={counts.active_in_flight} label="in flight" />
        <StatGrid
          rows={[
            { label: "pending", value: counts.pending, tone: "neutral" },
            { label: "in progress", value: counts.in_progress, tone: "warning" },
            { label: "finished", value: counts.finished, tone: "success" },
            { label: "failed", value: counts.failed, tone: "danger" },
            { label: "partial", value: counts.partial_failure, tone: "warning" },
            { label: "aborted", value: counts.aborted, tone: "neutral" },
          ]}
        />
      </CardBody>
    </Card>
  );
}

function ChannelsCard({ counts }: { counts: { channels: number; visible_channels: number; listings: number; subscribed_users: number } }) {
  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>Channels</CardTitle>
          <Link
            to="/channels"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            details →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <BigNumber value={counts.channels} label="channels" />
        <StatGrid
          rows={[
            { label: "visible", value: counts.visible_channels, tone: "success" },
            { label: "listings", value: counts.listings, tone: "neutral" },
            { label: "subscribed users", value: counts.subscribed_users, tone: "neutral" },
          ]}
        />
      </CardBody>
    </Card>
  );
}

function MenderCard({
  health,
}: {
  health: {
    server_url: string;
    pat_state: string;
    pat_expires_at: string | null;
    pat_last_verified_at: string | null;
    days_to_expiry: number | null;
  };
}) {
  const tone =
    health.pat_state === "valid"
      ? "success"
      : health.pat_state === "expiring_soon" || health.pat_state === "expiring_imminent"
        ? "warning"
        : health.pat_state === "invalid"
          ? "danger"
          : "neutral";

  return (
    <Card>
      <CardHeader>
        <div className="flex items-baseline justify-between">
          <CardTitle>Mender Server</CardTitle>
          <Link
            to="/system/mender"
            className="text-xs text-slate-500 hover:underline dark:text-slate-400"
          >
            bootstrap →
          </Link>
        </div>
      </CardHeader>
      <CardBody>
        <div className="flex items-baseline justify-between gap-2">
          <Pill tone={tone}>{health.pat_state.replace(/_/g, " ")}</Pill>
          {health.days_to_expiry != null ? (
            <span className="text-xs text-slate-500 dark:text-slate-400">
              {health.days_to_expiry}d to expiry
            </span>
          ) : null}
        </div>
        <dl className="mt-3 grid grid-cols-1 gap-1 text-xs text-slate-600 dark:text-slate-300">
          <div>
            <dt className="text-slate-400">URL</dt>
            <dd className="truncate font-mono">{health.server_url || "—"}</dd>
          </div>
          <div>
            <dt className="text-slate-400">last verified</dt>
            <dd className="font-mono">{formatTimestamp(health.pat_last_verified_at)}</dd>
          </div>
          <div>
            <dt className="text-slate-400">expires</dt>
            <dd className="font-mono">{formatTimestamp(health.pat_expires_at)}</dd>
          </div>
        </dl>
      </CardBody>
    </Card>
  );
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
  rows: { label: string; value: number; tone: "neutral" | "success" | "warning" | "danger" }[];
}) {
  return (
    <ul className="flex flex-col gap-1 text-xs">
      {rows.map((r) => (
        <li key={r.label} className="flex items-center justify-between">
          <span className="text-slate-500 dark:text-slate-400">{r.label}</span>
          <Pill tone={r.tone}>{r.value}</Pill>
        </li>
      ))}
    </ul>
  );
}

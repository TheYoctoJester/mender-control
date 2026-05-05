import { Link } from "react-router-dom";
import { useAdminOverview } from "../lib/queries/overview";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";

// OverviewPage is the admin landing page. Aggregates fleet,
// deployment, channel, and Mender PAT state into four small
// cards. Auto-refreshes every 30s via the underlying useQuery
// refetchInterval.
export function OverviewPage() {
  const { data, isLoading, isError, error } = useAdminOverview();

  if (isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (isError || !data) {
    return <StatePanel kind="error" error={error} message="Failed to load overview." />;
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
    device_sync_interval_seconds: number;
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

  // pat_last_verified_at is bumped both by the API on PUT
  // /system/mender/pat (the initial probe) and by the worker on
  // every successful device_sync. The freshness pill labels the
  // row "PAT verified" — the underlying semantic of the field —
  // rather than "device sync", which would lie immediately after
  // a probe-only configure. A long gap still means trouble (worker
  // down, queue stuck, or PAT silently revoked) so the staleness
  // tone calculation is unchanged.
  const verified = freshnessFor(
    health.pat_last_verified_at,
    health.device_sync_interval_seconds,
    health.pat_state,
  );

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
          <Pill tone={tone}>{humanizePATState(health.pat_state)}</Pill>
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
            <dt className="text-slate-400">PAT verified</dt>
            <dd className="flex items-center gap-2">
              <span className="font-mono">
                {formatTimestamp(health.pat_last_verified_at)}
              </span>
              <Pill tone={verified.tone}>{verified.label}</Pill>
            </dd>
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

// humanizePATState converts the wire enum value into something
// readable. "expiring_imminent" reads ungrammatically as "expiring
// imminent" if we just replace underscores; this maps the values
// we care about and falls back to the underscore-stripped form.
function humanizePATState(s: string): string {
  switch (s) {
    case "valid":
      return "valid";
    case "expiring_soon":
      return "expiring soon";
    case "expiring_imminent":
      return "expires very soon";
    case "invalid":
      return "invalid";
    case "unconfigured":
      return "not configured";
    default:
      return s.replace(/_/g, " ");
  }
}

// freshnessFor derives a tone+label for the PAT-verified staleness
// pill. Returns "not yet" for unconfigured PATs and the never-
// verified case (no point alarming on a fresh deployment); "fresh"
// inside one sync interval; "ageing" up to 2x; "stale" past that.
function freshnessFor(
  lastVerifiedAt: string | null,
  intervalSeconds: number,
  patState: string,
): { tone: "neutral" | "success" | "warning" | "danger"; label: string } {
  if (patState === "unconfigured" || !lastVerifiedAt) {
    return { tone: "neutral", label: "not yet" };
  }
  const interval = (intervalSeconds || 900) * 1000;
  const ageMs = Date.now() - new Date(lastVerifiedAt).getTime();
  if (ageMs <= interval) return { tone: "success", label: "fresh" };
  if (ageMs <= 2 * interval) return { tone: "warning", label: "ageing" };
  // For any longer gap, surface the rough age so the admin can see
  // at a glance whether the worker is days behind or seconds.
  const minutes = Math.floor(ageMs / 60_000);
  if (minutes < 60) return { tone: "danger", label: `stale (${minutes}m)` };
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return { tone: "danger", label: `stale (${hours}h)` };
  const days = Math.floor(hours / 24);
  return { tone: "danger", label: `stale (${days}d)` };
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

import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useAbortDeployment, useGetDeployment } from "../lib/queries/deployments";
import { useAuth } from "../lib/auth/hooks";
import { Cap } from "../lib/auth/capabilities";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type {
  DeploymentChunkItem,
  DeploymentDetail,
  DeploymentStatistics,
  DeploymentStatus,
} from "../lib/api/types";

const TERMINAL_STATUSES: DeploymentStatus[] = [
  "finished",
  "failed",
  "partial_failure",
  "aborted",
];

const statusTone: Record<DeploymentStatus, "neutral" | "success" | "warning" | "danger"> = {
  pending: "neutral",
  in_progress: "warning",
  finished: "success",
  failed: "danger",
  partial_failure: "warning",
  aborted: "neutral",
};

const creationTone = {
  pending_create: "neutral",
  created: "success",
  create_failed: "danger",
} as const;

type Mode = "admin" | "me";

type Props = {
  mode?: Mode;
};

export function DeploymentDetailPage({ mode = "admin" }: Props) {
  const { id } = useParams<{ id: string }>();
  const detail = useGetDeployment(id);
  const abort = useAbortDeployment();
  const confirm = useConfirm();
  const { user, can } = useAuth();
  const [error, setError] = useState<string | null>(null);

  const backTo = mode === "me" ? "/me/deployments" : "/deployments";
  const backLabel = mode === "me" ? "All my deployments" : "All deployments";

  const data = detail.data;
  const isTerminal = data ? TERMINAL_STATUSES.includes(data.deployment.status) : true;
  // Abort is allowed for platform admins, the initiator, or a caller
  // with deployment:abort in the deployment's org — mirroring the
  // backend so we don't show a button that 403s.
  const canAbort =
    !!data &&
    (user?.role === "platform_admin" ||
      data.deployment.initiated_by_user_id === user?.id ||
      (data.deployment.organization_id != null &&
        can(Cap.DeploymentAbort, data.deployment.organization_id)));

  async function onAbort() {
    if (!data) return;
    const ok = await confirm({
      title: "Abort deployment?",
      body: (
        <>
          Abort <code className="font-mono">{data.deployment.name}</code>?
          Devices already past install will continue, but no further
          {mode === "admin" ? " chunks " : " devices "}will start.
        </>
      ),
      confirmLabel: "Abort",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await abort.mutateAsync(data.deployment.id);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not abort.");
        return;
      }
      setError("Could not abort. Network error?");
    }
  }

  if (detail.isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (detail.isError) {
    return <StatePanel kind="error" error={detail.error} message="Failed to load deployment." />;
  }
  if (!data) return null;

  return (
    <div className="flex flex-col gap-4">
      <div className="text-xs">
        <Link to={backTo} className="text-slate-500 hover:underline dark:text-slate-400">
          ← {backLabel}
        </Link>
      </div>

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <div>
              <CardTitle>{data.deployment.name}</CardTitle>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                {/* End users don't have a model of "chunks" — that's
                    an internal sharding artefact of the upstream
                    deployment limit. Show only device count + start
                    time for them; admins still see chunk math
                    because they care about polling progress. */}
                {data.deployment.device_count} device
                {data.deployment.device_count === 1 ? "" : "s"}
                {mode === "admin" ? (
                  <>
                    {" "}· {data.chunks.length} chunk
                    {data.chunks.length === 1 ? "" : "s"}
                  </>
                ) : null}{" "}
                · started{" "}
                {formatTimestamp(data.deployment.started_at ?? data.deployment.created_at)}
              </p>
            </div>
            <div className="flex items-center gap-2">
              <Pill tone={statusTone[data.deployment.status]}>{data.deployment.status}</Pill>
              {!isTerminal && canAbort ? (
                <Button variant="secondary" size="sm" onClick={onAbort} disabled={abort.isPending}>
                  {abort.isPending ? "Aborting…" : "Abort"}
                </Button>
              ) : null}
            </div>
          </div>
        </CardHeader>
        <CardBody>
          <StatisticsGrid stats={data.deployment.statistics} />
          {error ? (
            <div className="mt-3 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {error}
            </div>
          ) : null}
        </CardBody>
      </Card>

      {/* The Chunks card is admin-only. Chunks are this product's
          shard of one logical deployment over Mender Server's
          per-deployment device limit; an end user's mental model
          is "my deployment" singular and the chunk decomposition
          plus per-chunk Mender ids and poll timestamps are noise
          to them. The header card already carries the per-status
          aggregate that matters: "X of Y devices done". */}
      {mode === "admin" ? (
        <Card>
          <CardHeader>
            <CardTitle>Chunks</CardTitle>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Each chunk is one deployment on Mender Server. Mender's per-deployment device
              limit keeps a single rollout from holding more than 5000 devices.
            </p>
          </CardHeader>
          <CardBody className="p-0">
            {!data.chunks.length ? (
              <StatePanel kind="empty" message="No chunks yet." />
            ) : (
              <div className="overflow-x-auto">
                <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                  <thead className="bg-slate-50 dark:bg-slate-950">
                    <tr>
                      <Th>Chunk</Th>
                      <Th>Status</Th>
                      <Th>Mender id</Th>
                      <Th>Devices</Th>
                      <Th>Last polled</Th>
                      <Th>Next poll</Th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                    {data.chunks.map((c) => (
                      <ChunkRow key={c.id} chunk={c} />
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardBody>
        </Card>
      ) : null}
    </div>
  );
}

function ChunkRow({ chunk }: { chunk: DeploymentChunkItem }) {
  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <div className="text-sm">
          {chunk.chunk_index + 1} / {chunk.chunk_total}
        </div>
        <div className="text-xs text-slate-500 dark:text-slate-400">
          {chunk.device_ids.length} device{chunk.device_ids.length === 1 ? "" : "s"}
        </div>
      </Td>
      <Td>
        <div className="flex flex-col items-start gap-1">
          <Pill tone={creationTone[chunk.creation_status]}>{chunk.creation_status}</Pill>
          {chunk.creation_status === "created" ? (
            <Pill tone="neutral">{chunk.status || "—"}</Pill>
          ) : null}
          {chunk.creation_error ? (
            <span className="text-xs text-red-600">{chunk.creation_error}</span>
          ) : null}
        </div>
      </Td>
      <Td>
        {chunk.mender_deployment_id ? (
          <code className="font-mono text-xs">{chunk.mender_deployment_id}</code>
        ) : (
          <span className="text-slate-400">—</span>
        )}
      </Td>
      <Td>{chunk.device_ids.length}</Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(chunk.last_polled_at)}</span>
      </Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(chunk.next_poll_at)}</span>
      </Td>
    </tr>
  );
}

function StatisticsGrid({ stats }: { stats: DeploymentStatistics }) {
  const cells: { label: string; value: number }[] = [
    { label: "Total", value: stats.total },
    { label: "Pending", value: stats.pending },
    { label: "Downloading", value: stats.downloading },
    { label: "Installing", value: stats.installing },
    { label: "Rebooting", value: stats.rebooting },
    { label: "Success", value: stats.success },
    { label: "Failed", value: stats.failed },
    { label: "No artifact", value: stats.noartifact },
    { label: "Already installed", value: stats.already_installed },
    { label: "Aborted", value: stats.aborted },
    { label: "Decommissioned", value: stats.decommissioned },
  ];
  return (
    <div className="grid grid-cols-2 gap-2 text-xs sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-6">
      {cells.map((c) => (
        <div
          key={c.label}
          className="rounded-md border border-slate-200 bg-slate-50 p-2 dark:border-slate-800 dark:bg-slate-950"
        >
          <div className="text-[0.65rem] uppercase tracking-wide text-slate-500">{c.label}</div>
          <div className="font-mono text-sm">{c.value}</div>
        </div>
      ))}
    </div>
  );
}

export type { DeploymentDetail };

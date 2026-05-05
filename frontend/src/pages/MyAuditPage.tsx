import { useListMyAudit } from "../lib/queries/myAudit";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import {
  formatTimestamp,
  humanizeAuditAction,
  humanizeAuditSubject,
} from "../lib/format";
import type { AuditEvent } from "../lib/api/types";

const severityTone: Record<AuditEvent["severity"], "neutral" | "warning" | "danger"> = {
  info: "neutral",
  warning: "warning",
  error: "danger",
};

// MyAuditPage shows the end-user a feed of audit events the
// backend deems they're allowed to see: events where they are the
// actor, or the subject is a device they actively own. This is
// how an end user finds out, e.g., "an admin assigned me this
// device on Tuesday" or "my deployment hit a failure on chunk 3".
export function MyAuditPage() {
  const { data, isLoading, isError, error } = useListMyAudit({ page_size: 100 });

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Activity</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Audit events involving you or one of your devices. Newest first.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {isLoading ? (
            <StatePanel kind="loading" />
          ) : isError ? (
            <StatePanel kind="error" error={error} message="Failed to load activity." />
          ) : !data?.items.length ? (
            <StatePanel
              kind="empty"
              message="No activity yet. Sign-ins, deployments you start, and admin actions on your devices show up here."
            />
          ) : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {data.items.map((e) => (
                <li key={e.id} className="px-4 py-3 text-sm">
                  <div className="flex flex-wrap items-baseline justify-between gap-2">
                    <div className="flex items-baseline gap-2">
                      <span className="font-medium text-slate-800 dark:text-slate-100">
                        {humanizeAuditAction(e.action)}
                      </span>
                      <Pill tone={severityTone[e.severity]}>{e.severity}</Pill>
                    </div>
                    <span className="font-mono text-xs text-slate-500 dark:text-slate-400">
                      {formatTimestamp(e.occurred_at)}
                    </span>
                  </div>
                  <div className="mt-1 text-xs text-slate-500 dark:text-slate-400">
                    {e.actor ? (
                      <>
                        by <strong>{e.actor.email}</strong>
                      </>
                    ) : (
                      <>by <em>system</em></>
                    )}{" "}
                    on {humanizeAuditSubject(e.subject.type)}{" "}
                    <code className="font-mono">{e.subject.id.slice(0, 8)}…</code>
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

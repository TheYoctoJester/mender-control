import { useState } from "react";
import { useListAudit } from "../lib/queries/audit";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input, Select } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import type { ListAuditParams } from "../lib/api/types";
import { formatTimestamp } from "../lib/format";

const severityTone = {
  info: "neutral",
  warning: "warning",
  error: "danger",
} as const;

export function AuditPage() {
  const [filters, setFilters] = useState<ListAuditParams>({ page_size: 100 });

  const { data, isLoading, isError, error } = useListAudit(filters);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Audit log</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Authentication, user-management, and system-config events. Server caps at 90-day
            ranges; leave from/to empty to see the most recent.
          </p>
        </CardHeader>
        <CardBody>
          <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-4">
            <Field label="Action contains" htmlFor="a-action">
              <Input
                id="a-action"
                placeholder="user.login"
                value={filters.action ?? ""}
                onChange={(e) => setFilters({ ...filters, action: e.target.value || undefined })}
              />
            </Field>
            <Field label="Severity" htmlFor="a-sev">
              <Select
                id="a-sev"
                value={filters.severity ?? ""}
                onChange={(e) =>
                  setFilters({
                    ...filters,
                    severity: (e.target.value || undefined) as ListAuditParams["severity"],
                  })
                }
              >
                <option value="">Any</option>
                <option value="info">info</option>
                <option value="warning">warning</option>
                <option value="error">error</option>
              </Select>
            </Field>
            <Field label="From (ISO)" htmlFor="a-from">
              <Input
                id="a-from"
                placeholder="2026-04-01T00:00:00Z"
                value={filters.from ?? ""}
                onChange={(e) => setFilters({ ...filters, from: e.target.value || undefined })}
              />
            </Field>
            <Field label="To (ISO)" htmlFor="a-to">
              <Input
                id="a-to"
                placeholder="2026-05-01T00:00:00Z"
                value={filters.to ?? ""}
                onChange={(e) => setFilters({ ...filters, to: e.target.value || undefined })}
              />
            </Field>
          </div>
        </CardBody>
      </Card>

      <Card>
        <CardBody className="p-0">
          {isLoading ? (
            <div className="p-8 text-center text-sm text-slate-500">Loading…</div>
          ) : isError ? (
            <div className="p-8 text-center text-sm text-red-600">
              {(error as Error)?.message ?? "Failed to load audit log."}
            </div>
          ) : !data?.items.length ? (
            <div className="p-8 text-center text-sm text-slate-500">No events match.</div>
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Timestamp</Th>
                    <Th>Severity</Th>
                    <Th>Actor</Th>
                    <Th>Action</Th>
                    <Th>Subject</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {data.items.map((e) => (
                    <tr key={e.id} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                      <Td>
                        <span className="font-mono text-xs">
                          {formatTimestamp(e.occurred_at)}
                        </span>
                      </Td>
                      <Td>
                        <Pill tone={severityTone[e.severity] ?? "neutral"}>{e.severity}</Pill>
                      </Td>
                      <Td>
                        {e.actor ? (
                          e.actor.email
                        ) : (
                          <span className="text-slate-400">system</span>
                        )}
                      </Td>
                      <Td>
                        <code className="text-xs">{e.action}</code>
                      </Td>
                      <Td>
                        {e.subject.type ? (
                          <span className="text-xs text-slate-600 dark:text-slate-400">
                            {e.subject.type}
                            {e.subject.id ? ` ${e.subject.id.slice(0, 8)}…` : ""}
                          </span>
                        ) : (
                          "—"
                        )}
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

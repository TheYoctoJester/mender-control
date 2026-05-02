import { useMemo, useState } from "react";
import { useListAudit } from "../lib/queries/audit";
import { useListUsers } from "../lib/queries/users";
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

// Subject types the audit pipeline can stamp. Sourced from
// internal/domain/audit/model.go's SubjectType enum. The
// "catalog_entry" string is preserved verbatim for backward
// compatibility (slice 8.1 renamed the constant to SubjectListing
// but kept the persisted string); the dropdown shows "listing" for
// readability.
const SUBJECT_TYPES: { value: string; label: string }[] = [
  { value: "user", label: "user" },
  { value: "device", label: "device" },
  { value: "deployment", label: "deployment" },
  { value: "catalog_entry", label: "listing" },
  { value: "pat", label: "pat" },
  { value: "system", label: "system" },
];

// Convert a YYYY-MM-DD value from a date input into RFC 3339 the
// backend's time.Parse expects. Returns undefined for blank input.
function dateToRFC3339(d: string, suffix: string): string | undefined {
  if (!d) return undefined;
  return d + suffix;
}

export function AuditPage() {
  const [actionExact, setActionExact] = useState("");
  const [severity, setSeverity] = useState<ListAuditParams["severity"]>(undefined);
  const [actorID, setActorID] = useState("");
  const [subjectType, setSubjectType] = useState("");
  const [subjectIDPartial, setSubjectIDPartial] = useState("");
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");

  const filters: ListAuditParams = useMemo(
    () => ({
      action: actionExact || undefined,
      severity,
      actor_id: actorID || undefined,
      subject_type: subjectType || undefined,
      // The backend expects exact subject_id; the SPA only exposes
      // subject_id when the admin pasted the full UUID. Anything
      // shorter is treated as a hint we don't pass server-side
      // (we filter the rendered rows client-side instead).
      subject_id: subjectIDPartial.length === 36 ? subjectIDPartial : undefined,
      from: dateToRFC3339(fromDate, "T00:00:00Z"),
      to: dateToRFC3339(toDate, "T23:59:59Z"),
      page_size: 100,
    }),
    [actionExact, severity, actorID, subjectType, subjectIDPartial, fromDate, toDate],
  );

  const { data, isLoading, isError, error } = useListAudit(filters);
  const users = useListUsers({ page_size: 200 });

  // Local subject-id filter for "starts with"-style searches the
  // backend's exact-equality endpoint can't express.
  const filteredItems = useMemo(() => {
    const items = data?.items ?? [];
    if (subjectIDPartial.length > 0 && subjectIDPartial.length < 36) {
      const needle = subjectIDPartial.toLowerCase();
      return items.filter((e) => e.subject.id?.toLowerCase().startsWith(needle));
    }
    return items;
  }, [data?.items, subjectIDPartial]);

  function clearFilters() {
    setActionExact("");
    setSeverity(undefined);
    setActorID("");
    setSubjectType("");
    setSubjectIDPartial("");
    setFromDate("");
    setToDate("");
  }

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Audit log</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Authentication, ownership, deployment, and configuration events. Server caps the
            from/to range at 90 days; leave both empty to see the most recent.
          </p>
        </CardHeader>
        <CardBody className="flex flex-col gap-3">
          <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-4">
            <Field
              label="Action"
              htmlFor="a-action"
              hint="exact match — e.g. user.login"
            >
              <Input
                id="a-action"
                placeholder="user.login"
                value={actionExact}
                onChange={(e) => setActionExact(e.target.value)}
              />
            </Field>
            <Field label="Severity" htmlFor="a-sev">
              <Select
                id="a-sev"
                value={severity ?? ""}
                onChange={(e) =>
                  setSeverity((e.target.value || undefined) as ListAuditParams["severity"])
                }
              >
                <option value="">Any</option>
                <option value="info">info</option>
                <option value="warning">warning</option>
                <option value="error">error</option>
              </Select>
            </Field>
            <Field label="Actor" htmlFor="a-actor">
              <Select
                id="a-actor"
                value={actorID}
                onChange={(e) => setActorID(e.target.value)}
              >
                <option value="">Any</option>
                {(users.data?.items ?? []).map((u) => (
                  <option key={u.id} value={u.id}>
                    {u.email}
                  </option>
                ))}
              </Select>
            </Field>
            <Field label="Subject type" htmlFor="a-subj-type">
              <Select
                id="a-subj-type"
                value={subjectType}
                onChange={(e) => setSubjectType(e.target.value)}
              >
                <option value="">Any</option>
                {SUBJECT_TYPES.map((s) => (
                  <option key={s.value} value={s.value}>
                    {s.label}
                  </option>
                ))}
              </Select>
            </Field>
          </div>
          <div className="grid gap-3 md:grid-cols-2 lg:grid-cols-4">
            <Field label="From" htmlFor="a-from">
              <Input
                id="a-from"
                type="date"
                value={fromDate}
                onChange={(e) => setFromDate(e.target.value)}
              />
            </Field>
            <Field label="To" htmlFor="a-to">
              <Input
                id="a-to"
                type="date"
                value={toDate}
                onChange={(e) => setToDate(e.target.value)}
              />
            </Field>
            <Field
              label="Subject ID"
              htmlFor="a-subj-id"
              hint="full UUID matches exactly; 1–35 chars filter client-side"
            >
              <Input
                id="a-subj-id"
                placeholder="prefix or UUID"
                value={subjectIDPartial}
                onChange={(e) => setSubjectIDPartial(e.target.value)}
              />
            </Field>
            <div className="flex items-end">
              <button
                type="button"
                onClick={clearFilters}
                className="text-xs text-slate-500 hover:text-slate-700 hover:underline dark:text-slate-400 dark:hover:text-slate-200"
              >
                Clear all filters
              </button>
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
              {(error as Error)?.message ?? "Failed to load audit log."}
            </div>
          ) : !filteredItems.length ? (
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
                  {filteredItems.map((e) => (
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
                            {e.subject.type === "catalog_entry" ? "listing" : e.subject.type}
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

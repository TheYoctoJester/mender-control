import { Fragment, useMemo, useState } from "react";
import { useSearchParams } from "react-router-dom";
import { useListAudit } from "../lib/queries/audit";
import { useListUsers } from "../lib/queries/users";
import { useAuth } from "../lib/auth/hooks";
import { useCurrentOrg } from "../lib/org/context";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input, Select } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import type { AuditEvent, ListAuditParams } from "../lib/api/types";
import { formatTimestamp, humanizeAuditSubject } from "../lib/format";

const severityTone = {
  info: "neutral",
  warning: "warning",
  error: "danger",
} as const;

// Subject types the audit pipeline can stamp. The dropdown sends
// human-friendly aliases the API normalizes server-side (e.g.
// "listing" maps to audit.SubjectListing which still persists as
// "catalog_entry" for backward compatibility with pre-rename rows);
// the SPA never exposes the legacy string in the URL or option
// value.
const SUBJECT_TYPES: { value: string; label: string }[] = [
  { value: "user", label: "user" },
  { value: "device", label: "device" },
  { value: "deployment", label: "deployment" },
  { value: "listing", label: "listing" },
  { value: "channel", label: "channel" },
  { value: "organization", label: "organization" },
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
  // Seed filters from the URL so other pages can deep-link in
  // (e.g. /audit?actor_id=<uuid> from UserDetailPage). Reads once
  // on mount; subsequent typing into the form updates local state
  // only — we deliberately don't sync back to the URL because the
  // filter set is busy and would clutter browser history.
  const [searchParams] = useSearchParams();
  const [actionExact, setActionExact] = useState(searchParams.get("action") ?? "");
  const [severity, setSeverity] = useState<ListAuditParams["severity"]>(
    (searchParams.get("severity") as ListAuditParams["severity"]) ?? undefined,
  );
  const [actorID, setActorID] = useState(searchParams.get("actor_id") ?? "");
  const [subjectType, setSubjectType] = useState(searchParams.get("subject_type") ?? "");
  const [subjectIDPartial, setSubjectIDPartial] = useState(searchParams.get("subject_id") ?? "");
  const [fromDate, setFromDate] = useState("");
  const [toDate, setToDate] = useState("");

  const { user } = useAuth();
  const isPlatformAdmin = user?.role === "platform_admin";
  const { currentOrgID } = useCurrentOrg();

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
      organization_id: currentOrgID || undefined,
      page_size: 100,
    }),
    [actionExact, severity, actorID, subjectType, subjectIDPartial, fromDate, toDate, currentOrgID],
  );

  const { data, isLoading, isError, error } = useListAudit(filters);
  // Actor email resolution needs the platform user directory; org-level
  // auditors see actor ids instead (the directory 403s for them).
  const users = useListUsers({ page_size: 200 }, { enabled: isPlatformAdmin });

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

  // Tracks which audit row IDs are currently expanded to show
  // metadata. We hold a Set to permit multiple-open rows; a sharp
  // admin comparing two events benefits from seeing both at once.
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  function toggleExpanded(id: string) {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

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
            from/to range at 90 days; leave both empty to see the most recent. Click a row to
            reveal its metadata (visible to platform admins only — includes IPs, user agents,
            and full identifiers).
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
            <StatePanel kind="loading" />
          ) : isError ? (
            <StatePanel kind="error" error={error} message="Failed to load audit log." />
          ) : !filteredItems.length ? (
            <StatePanel kind="empty" message="No events match." />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>{" "}</Th>
                    <Th>Timestamp</Th>
                    <Th>Severity</Th>
                    <Th>Actor</Th>
                    <Th>Action</Th>
                    <Th>Subject</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {filteredItems.map((e) => {
                    const md = e.metadata ?? {};
                    const hasMetadata = Object.keys(md).length > 0;
                    const isOpen = expanded.has(e.id);
                    return (
                      <Fragment key={e.id}>
                        <tr
                          className={
                            "hover:bg-slate-50 dark:hover:bg-slate-900 " +
                            (hasMetadata ? "cursor-pointer" : "")
                          }
                          onClick={hasMetadata ? () => toggleExpanded(e.id) : undefined}
                        >
                          <Td>
                            {hasMetadata ? (
                              <span
                                aria-hidden
                                className="inline-block w-3 select-none text-slate-500 dark:text-slate-400"
                              >
                                {isOpen ? "▾" : "▸"}
                              </span>
                            ) : (
                              <span aria-hidden className="inline-block w-3" />
                            )}
                          </Td>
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
                                {humanizeAuditSubject(e.subject.type)}
                                {e.subject.id ? ` ${e.subject.id.slice(0, 8)}…` : ""}
                              </span>
                            ) : (
                              "—"
                            )}
                          </Td>
                        </tr>
                        {isOpen && hasMetadata ? (
                          <tr className="bg-slate-50 dark:bg-slate-950">
                            <Td colSpan={6}>
                              <AuditMetadataPanel event={e} />
                            </Td>
                          </tr>
                        ) : null}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

// AuditMetadataPanel renders the per-event metadata blob in two
// shapes: a compact key/value list for shallow string/number
// values, and a pretty-printed JSON block for nested objects /
// arrays (e.g. `changes` on user.update). The full subject id is
// also surfaced here since the table truncates it for layout.
function AuditMetadataPanel({ event }: { event: AuditEvent }) {
  const md = event.metadata ?? {};
  const entries = Object.entries(md);
  const simple = entries.filter(([, v]) => isSimpleValue(v));
  const complex = entries.filter(([, v]) => !isSimpleValue(v));
  return (
    <div className="flex flex-col gap-3 px-2 py-3">
      <div className="grid gap-x-6 gap-y-1 text-xs sm:grid-cols-2">
        <div className="flex items-baseline gap-2">
          <span className="font-medium text-slate-500 dark:text-slate-400">event id</span>
          <code className="font-mono text-slate-700 dark:text-slate-300">{event.id}</code>
        </div>
        {event.subject.id ? (
          <div className="flex items-baseline gap-2">
            <span className="font-medium text-slate-500 dark:text-slate-400">subject id</span>
            <code className="font-mono text-slate-700 dark:text-slate-300">{event.subject.id}</code>
          </div>
        ) : null}
        {simple.map(([k, v]) => (
          <div key={k} className="flex items-baseline gap-2">
            <span className="font-medium text-slate-500 dark:text-slate-400">{k}</span>
            <span className="font-mono text-slate-700 dark:text-slate-300">
              {v === null || v === undefined ? "—" : String(v)}
            </span>
          </div>
        ))}
      </div>
      {complex.length > 0 ? (
        <pre className="max-h-96 overflow-auto rounded-md bg-white p-2 font-mono text-[0.7rem] text-slate-800 dark:bg-slate-900 dark:text-slate-200">
          {JSON.stringify(Object.fromEntries(complex), null, 2)}
        </pre>
      ) : null}
    </div>
  );
}

function isSimpleValue(v: unknown): boolean {
  if (v === null || v === undefined) return true;
  if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") return true;
  return false;
}

import { useState } from "react";
import { Link } from "react-router-dom";
import { useInbox } from "../lib/queries/inbox";
import { useAcceptClaim, useListClaimsForDevice, useRejectClaim } from "../lib/queries/claims";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type { DeviceClaim } from "../lib/api/types";

// InboxPage shows the admin's queue of pending actions. Today the
// only entry type is "device_claim" (slice 12); future types will
// add more sections without redesign — the typed InboxItem shape
// is already a discriminated union on the wire.
export function InboxPage() {
  const inbox = useInbox();

  const claims =
    (inbox.data?.items ?? [])
      .filter((it) => it.type === "device_claim" && it.claim != null)
      .map((it) => it.claim as DeviceClaim);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Inbox</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Items needing your attention. Resolve or refer; the rest of the team can&rsquo;t see what you
            see here.
          </p>
        </CardHeader>
        <CardBody className="p-0">
          {inbox.isLoading ? (
            <StatePanel kind="loading" />
          ) : inbox.isError ? (
            <StatePanel kind="error" error={inbox.error} message="Failed to load inbox." />
          ) : inbox.data?.pending_claims_count === 0 ? (
            <StatePanel kind="empty" message="Nothing to do right now." />
          ) : (
            <ul className="divide-y divide-slate-100 dark:divide-slate-800">
              {claims.map((c) => (
                <ClaimRow key={c.id} claim={c} />
              ))}
            </ul>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

// ClaimRow renders one pending device-claim item with Accept and
// Reject buttons. Both gate on a styled confirmation dialog —
// Accept writes an ownership row and auto-rejects sibling pending
// claims, which is irreversible from this page; Reject takes an
// optional note that is shown back to the claimant.
function ClaimRow({ claim }: { claim: DeviceClaim }) {
  const accept = useAcceptClaim();
  const reject = useRejectClaim();
  // Sibling-claim count is shown in the confirm body so the admin
  // can see how many other pending claims will be auto-rejected
  // when they accept this one.
  const deviceClaims = useListClaimsForDevice(claim.device_id);
  const confirm = useConfirm();
  const [rejectOpen, setRejectOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const siblingCount = (deviceClaims.data?.items ?? []).filter(
    (c) => c.status === "pending" && c.id !== claim.id,
  ).length;

  async function onAccept() {
    const ok = await confirm({
      title: "Accept claim?",
      body: (
        <>
          Assign{" "}
          <span className="font-mono">
            {claim.device_name || claim.device_id.slice(0, 8) + "…"}
          </span>{" "}
          to <span className="font-mono">{claim.claimant_email || claim.claimant_id}</span>.
          {siblingCount > 0 ? (
            <>
              {" "}This auto-rejects {siblingCount} other pending claim
              {siblingCount === 1 ? "" : "s"} on the same device.
            </>
          ) : null}{" "}
          Ownership transfers can only be undone by an admin via Unassign.
        </>
      ),
      confirmLabel: "Accept",
    });
    if (!ok) return;
    setError(null);
    try {
      await accept.mutateAsync({ claimID: claim.id, body: {} });
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not accept.");
        return;
      }
      setError("Could not accept. Network error?");
    }
  }

  return (
    <li className="px-4 py-3">
      <div className="flex flex-wrap items-baseline justify-between gap-3">
        <div>
          <div className="flex items-baseline gap-2 text-sm">
            <span className="font-medium">{claim.claimant_email || claim.claimant_id}</span>
            <span className="text-xs text-slate-500 dark:text-slate-400">wants</span>
            <Link
              to={`/devices/${claim.device_id}`}
              className="text-slate-900 hover:underline dark:text-slate-100"
            >
              {claim.device_name || claim.device_id.slice(0, 8) + "…"}
            </Link>
            {claim.device_type ? (
              <span className="text-xs text-slate-500 dark:text-slate-400">
                ({claim.device_type})
              </span>
            ) : null}
          </div>
          {claim.note ? (
            <div className="mt-1 text-xs text-slate-600 dark:text-slate-400 italic">
              &ldquo;{claim.note}&rdquo;
            </div>
          ) : null}
          <div className="mt-1 text-xs text-slate-400">
            <Pill tone="warning">pending</Pill>
            <span className="ml-2 font-mono">{formatTimestamp(claim.created_at)}</span>
          </div>
          {error ? <div className="mt-1 text-xs text-red-600">{error}</div> : null}
        </div>
        <div className="flex items-center gap-2">
          <Button
            size="sm"
            variant="primary"
            onClick={() => void onAccept()}
            disabled={accept.isPending || reject.isPending}
          >
            {accept.isPending ? "Accepting…" : "Accept"}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            onClick={() => setRejectOpen(true)}
            disabled={accept.isPending || reject.isPending}
          >
            Reject
          </Button>
        </div>
      </div>
      <RejectDialog
        open={rejectOpen}
        onClose={() => setRejectOpen(false)}
        claim={claim}
        onReject={async (note) => {
          setError(null);
          try {
            await reject.mutateAsync({ claimID: claim.id, body: { note } });
            setRejectOpen(false);
          } catch (err) {
            if (err instanceof ApiError) {
              setError(err.message || "Could not reject.");
              return;
            }
            setError("Could not reject. Network error?");
          }
        }}
      />
    </li>
  );
}

function RejectDialog({
  open,
  onClose,
  claim,
  onReject,
}: {
  open: boolean;
  onClose: () => void;
  claim: DeviceClaim;
  onReject: (note: string) => Promise<void>;
}) {
  const [note, setNote] = useState("");
  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="Reject claim"
      description={`${claim.claimant_email || claim.claimant_id} → ${claim.device_name || claim.device_id.slice(0, 8) + "…"}`}
    >
      <div className="flex flex-col gap-3">
        <Field label="Note (optional)" htmlFor="rj-note">
          <Textarea
            id="rj-note"
            rows={3}
            value={note}
            onChange={(e) => setNote(e.target.value)}
            placeholder="Sent to the claimant. Leave blank for no reason."
          />
        </Field>
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button onClick={() => void onReject(note)}>Reject</Button>
        </div>
      </div>
    </Dialog>
  );
}

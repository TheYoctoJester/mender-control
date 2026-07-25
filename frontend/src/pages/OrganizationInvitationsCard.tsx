import { useState } from "react";
import {
  useCreateInvitation,
  useOrganizationInvitations,
  useRevokeInvitation,
} from "../lib/queries/invitations";
import { useOrganizationRoles } from "../lib/queries/roles";
import type { Invitation } from "../lib/api/types";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Input, Select } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";

function statusTone(status: Invitation["status"]) {
  switch (status) {
    case "pending":
      return "info" as const;
    case "accepted":
      return "success" as const;
    default:
      return "neutral" as const;
  }
}

// InvitationsCard lets an org admin invite people by email to a role
// and manage pending invitations. Acceptance is via a single-use link
// surfaced on create (no email is sent).
export function InvitationsCard({ orgID }: { orgID: string }) {
  const invites = useOrganizationInvitations(orgID);
  const revoke = useRevokeInvitation();
  const confirm = useConfirm();
  const [inviting, setInviting] = useState(false);

  async function onRevoke(inv: Invitation) {
    const ok = await confirm({
      title: `Revoke the invitation for ${inv.email}?`,
      confirmLabel: "Revoke",
      tone: "danger",
    });
    if (!ok) return;
    await revoke.mutateAsync({ orgID, inviteID: inv.id }).catch(() => undefined);
  }

  return (
    <Card>
      <CardHeader>
        <div className="flex items-center justify-between">
          <CardTitle>Invitations</CardTitle>
          <Button size="sm" onClick={() => setInviting(true)}>
            Invite
          </Button>
        </div>
      </CardHeader>
      <CardBody>
        {invites.isLoading ? (
          <StatePanel kind="loading" />
        ) : invites.isError || !invites.data ? (
          <StatePanel kind="error" error={invites.error} message="Failed to load invitations." />
        ) : invites.data.items.length === 0 ? (
          <StatePanel kind="empty" message="No invitations yet." />
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-sm">
              <thead>
                <tr>
                  <Th>Email</Th>
                  <Th>Role</Th>
                  <Th>Status</Th>
                  <Th>Expires</Th>
                  <Th> </Th>
                </tr>
              </thead>
              <tbody>
                {invites.data.items.map((inv) => (
                  <tr key={inv.id}>
                    <Td>{inv.email}</Td>
                    <Td>{inv.role_name}</Td>
                    <Td>
                      <Pill tone={statusTone(inv.status)}>{inv.status}</Pill>
                    </Td>
                    <Td>{formatTimestamp(inv.expires_at)}</Td>
                    <Td>
                      {inv.status === "pending" ? (
                        <div className="flex justify-end">
                          <Button size="sm" variant="danger" onClick={() => void onRevoke(inv)}>
                            Revoke
                          </Button>
                        </div>
                      ) : null}
                    </Td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </CardBody>

      {inviting ? <InviteDialog orgID={orgID} onClose={() => setInviting(false)} /> : null}
    </Card>
  );
}

function InviteDialog({ orgID, onClose }: { orgID: string; onClose: () => void }) {
  const create = useCreateInvitation();
  const roles = useOrganizationRoles(orgID);
  const [email, setEmail] = useState("");
  const [roleID, setRoleID] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [link, setLink] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const roleOptions = roles.data?.items ?? [];
  // Default to Operator (least-privileged non-viewer default) when
  // available, matching the members-card add flow.
  const defaultRoleID =
    roleOptions.find((r) => r.key === "operator")?.id ?? roleOptions[0]?.id ?? "";

  async function onSend() {
    setError(null);
    const chosen = roleID || defaultRoleID;
    if (!chosen) {
      setError("No assignable role is available.");
      return;
    }
    try {
      const inv = await create.mutateAsync({ orgID, body: { email: email.trim(), role_id: chosen } });
      if (inv.token) {
        setLink(`${window.location.origin}/invite/${inv.token}`);
      } else {
        onClose();
      }
    } catch (err) {
      setError(err instanceof ApiError ? err.message || "Could not send the invitation." : "Could not send the invitation.");
    }
  }

  async function copy() {
    if (!link) return;
    try {
      await navigator.clipboard.writeText(link);
      setCopied(true);
    } catch {
      setCopied(false);
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()} title="Invite to this organization">
      {link ? (
        <div className="flex flex-col gap-3">
          <p className="text-sm text-slate-600 dark:text-slate-300">
            Invitation created. Share this single-use link with {email}; it expires in seven days.
          </p>
          <div className="flex items-center gap-2">
            <Input readOnly value={link} onFocus={(e) => e.currentTarget.select()} />
            <Button size="sm" variant="secondary" onClick={() => void copy()}>
              {copied ? "Copied" : "Copy"}
            </Button>
          </div>
          <div className="flex justify-end">
            <Button onClick={onClose}>Done</Button>
          </div>
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <Field label="Email" htmlFor="inv-email">
            <Input
              id="inv-email"
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="person@example.com"
            />
          </Field>
          <Field label="Role" htmlFor="inv-role">
            <Select
              id="inv-role"
              value={roleID || defaultRoleID}
              onChange={(e) => setRoleID(e.target.value)}
            >
              {roleOptions.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name}
                </option>
              ))}
            </Select>
          </Field>
          {error ? (
            <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {error}
            </div>
          ) : null}
          <div className="flex justify-end gap-2">
            <Button variant="secondary" onClick={onClose}>
              Cancel
            </Button>
            <Button onClick={() => void onSend()} disabled={create.isPending || email.trim() === ""}>
              {create.isPending ? "Creating…" : "Create invitation"}
            </Button>
          </div>
        </div>
      )}
    </Dialog>
  );
}

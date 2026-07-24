import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { useAcceptInvitation } from "../lib/queries/invitations";
import { useAuth } from "../lib/auth/hooks";
import { roleHome } from "../lib/auth/routes";
import type { AcceptInvitationResponse } from "../lib/api/types";
import { ApiError } from "../lib/api/client";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input } from "../lib/ui/Input";
import { PasswordInput } from "../lib/ui/PasswordInput";

// AcceptInvitePage handles the single-use invitation link. Existing
// accounts accept directly; an email with no account yet is prompted
// for a password to create one. The page is public (the token is the
// credential) but reads auth to route sensibly afterwards.
export function AcceptInvitePage() {
  const { token = "" } = useParams<{ token: string }>();
  const accept = useAcceptInvitation();
  const auth = useAuth();
  const navigate = useNavigate();

  const [needsPassword, setNeedsPassword] = useState(false);
  const [password, setPassword] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [done, setDone] = useState<AcceptInvitationResponse | null>(null);

  async function doAccept(withPassword: boolean) {
    setError(null);
    try {
      const res = await accept.mutateAsync({
        token,
        body: withPassword ? { password, display_name: displayName || undefined } : {},
      });
      setDone(res);
      // If already signed in, refresh so the new membership shows up.
      if (auth.user) void auth.refresh();
    } catch (err) {
      if (err instanceof ApiError && err.status === 422 && !withPassword) {
        // New account: reveal the password form.
        setNeedsPassword(true);
        return;
      }
      if (err instanceof ApiError && err.status === 404) {
        setError("This invitation is invalid or has already been used.");
        return;
      }
      if (err instanceof ApiError && err.status === 409) {
        setError("This invitation is no longer valid.");
        return;
      }
      setError(err instanceof ApiError ? err.message || "Could not accept the invitation." : "Could not accept the invitation.");
    }
  }

  return (
    <div className="mx-auto mt-16 max-w-md px-4">
      <Card>
        <CardHeader>
          <CardTitle>Organization invitation</CardTitle>
        </CardHeader>
        <CardBody>
          {done ? (
            <div className="flex flex-col gap-3">
              <p className="text-sm">
                You have joined <span className="font-medium">{done.organization_name}</span>.
              </p>
              {auth.user ? (
                <Button onClick={() => navigate(roleHome({ role: auth.user?.role, adminOrganizationIDs: auth.adminOrganizationIDs }))}>
                  Continue
                </Button>
              ) : (
                <Link to="/login" className="text-sm text-slate-600 hover:underline dark:text-slate-300">
                  Sign in to continue →
                </Link>
              )}
            </div>
          ) : needsPassword ? (
            <div className="flex flex-col gap-3">
              <p className="text-sm text-slate-600 dark:text-slate-300">
                Set a password to create your account and join.
              </p>
              <Field label="Display name" htmlFor="inv-name">
                <Input id="inv-name" value={displayName} onChange={(e) => setDisplayName(e.target.value)} />
              </Field>
              <Field label="Password" htmlFor="inv-pass" hint="At least 12 characters.">
                <PasswordInput id="inv-pass" value={password} onChange={(e) => setPassword(e.target.value)} />
              </Field>
              {error ? <ErrorBox message={error} /> : null}
              <Button onClick={() => void doAccept(true)} disabled={accept.isPending || password.length < 12}>
                {accept.isPending ? "Joining…" : "Create account & join"}
              </Button>
            </div>
          ) : (
            <div className="flex flex-col gap-3">
              <p className="text-sm text-slate-600 dark:text-slate-300">
                You have been invited to join an organization. Accept to gain access.
              </p>
              {error ? <ErrorBox message={error} /> : null}
              <Button onClick={() => void doAccept(false)} disabled={accept.isPending || token === ""}>
                {accept.isPending ? "Accepting…" : "Accept invitation"}
              </Button>
            </div>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

function ErrorBox({ message }: { message: string }) {
  return (
    <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
      {message}
    </div>
  );
}

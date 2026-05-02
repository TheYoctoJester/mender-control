import { useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  useGetUser,
  useResetUserPassword,
  useUpdateUser,
} from "../lib/queries/users";
import { useAuth } from "../lib/auth/hooks";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Input, Select } from "../lib/ui/Input";
import { PasswordInput } from "../lib/ui/PasswordInput";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { useAutoDismiss } from "../lib/ui/useAutoDismiss";
import { ApiError } from "../lib/api/client";
import { formatTimestamp, humanizeUserRole, humanizeUserStatus } from "../lib/format";
import type { UserRole } from "../lib/api/types";

// UserDetailPage hosts the four admin user-edit operations:
//   - rename (display_name) and re-role (role)
//   - email change (separate card; the side effects are louder)
//   - enable/disable status flip
//   - password reset (dialog)
//
// Self-edits are allowed but routed through a confirm dialog: the
// admin can demote themselves, change their own email, or reset
// their own password, but not by accident. The backend does no
// special-casing on self vs. other; the SPA is the seatbelt.

const profileSchema = z.object({
  display_name: z.string().min(1, "Display name is required"),
  role: z.enum(["platform_admin", "regular"]),
});
type ProfileValues = z.infer<typeof profileSchema>;

const emailSchema = z.object({
  email: z.string().email("Enter a valid email"),
});
type EmailValues = z.infer<typeof emailSchema>;

const passwordSchema = z.object({
  new_password: z.string().min(12, "At least 12 characters"),
});
type PasswordValues = z.infer<typeof passwordSchema>;

export function UserDetailPage() {
  const { id } = useParams<{ id: string }>();
  const detail = useGetUser(id);
  const auth = useAuth();
  const isSelf = !!auth.user && !!detail.data && auth.user.id === detail.data.id;

  if (detail.isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (detail.isError || !detail.data) {
    return (
      <StatePanel kind="error" error={detail.error} message="Failed to load user." />
    );
  }
  const u = detail.data;

  return (
    <div className="flex flex-col gap-4">
      <div className="text-xs">
        <Link to="/users" className="text-slate-500 hover:underline dark:text-slate-400">
          ← All users
        </Link>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>{u.email}</CardTitle>
          <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
            Joined {formatTimestamp(u.created_at)} ·{" "}
            {u.last_login_at
              ? `last login ${formatTimestamp(u.last_login_at)}`
              : "never logged in"}
          </p>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <Pill tone={u.role === "platform_admin" ? "warning" : "neutral"}>
              {humanizeUserRole(u.role)}
            </Pill>
            <Pill tone={u.status === "active" ? "success" : "warning"}>
              {humanizeUserStatus(u.status)}
            </Pill>
            {isSelf ? <Pill tone="neutral">you</Pill> : null}
            {typeof u.device_count === "number" ? (
              <span className="text-slate-500 dark:text-slate-400">
                {u.device_count} device{u.device_count === 1 ? "" : "s"} owned
              </span>
            ) : null}
          </div>
          <div className="mt-3 flex flex-wrap gap-3 text-xs">
            <Link
              to={`/audit?actor_id=${u.id}`}
              className="text-brand hover:underline"
            >
              View activity (acted as) →
            </Link>
            <Link
              to={`/audit?subject_type=user&subject_id=${u.id}`}
              className="text-brand hover:underline"
            >
              View changes to this user →
            </Link>
          </div>
        </CardBody>
      </Card>

      <ProfileCard userID={u.id} initial={u} isSelf={isSelf} />
      <EmailCard userID={u.id} initialEmail={u.email} isSelf={isSelf} />
      <StatusCard userID={u.id} status={u.status} email={u.email} isSelf={isSelf} />
      <PasswordCard userID={u.id} email={u.email} isSelf={isSelf} />
    </div>
  );
}

function ProfileCard({
  userID,
  initial,
  isSelf,
}: {
  userID: string;
  initial: { display_name: string; role: UserRole };
  isSelf: boolean;
}) {
  const update = useUpdateUser();
  const [serverError, setServerError] = useState<string | null>(null);
  const [savedNotice, setSavedNotice] = useAutoDismiss();
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [pendingValues, setPendingValues] = useState<ProfileValues | null>(null);

  const form = useForm<ProfileValues>({
    resolver: zodResolver(profileSchema),
    defaultValues: {
      display_name: initial.display_name,
      role: initial.role,
    },
  });

  // Key the form-reset on userID, NOT on the field values, so an
  // unrelated cache refetch (window-focus, mutation invalidation
  // elsewhere) does not clobber the admin's in-progress edits. The
  // form is also re-baselined inside doSave after a successful
  // PATCH so isDirty flips back to false.
  useEffect(() => {
    form.reset({ display_name: initial.display_name, role: initial.role });
  }, [userID]); // eslint-disable-line react-hooks/exhaustive-deps

  function onSubmit(values: ProfileValues) {
    setServerError(null);
    setSavedNotice(null);
    const roleChanging = values.role !== initial.role;
    if (isSelf && roleChanging) {
      setPendingValues(values);
      setConfirmOpen(true);
      return;
    }
    void doSave(values);
  }

  async function doSave(values: ProfileValues) {
    try {
      await update.mutateAsync({
        id: userID,
        body: {
          display_name: values.display_name,
          role: values.role,
        },
      });
      // Re-baseline the form so the just-submitted values become
      // the new "clean" state (isDirty = false).
      form.reset(values);
      setSavedNotice("Saved.");
    } catch (err) {
      if (err instanceof ApiError) {
        setServerError(err.message || "Could not save.");
        return;
      }
      setServerError("Could not save. Network error?");
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Profile</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Display name and role.
        </p>
      </CardHeader>
      <CardBody>
        <form
          className="flex flex-col gap-3"
          onSubmit={form.handleSubmit(onSubmit)}
          noValidate
        >
          <Field
            label="Display name"
            htmlFor="up-name"
            error={form.formState.errors.display_name?.message}
          >
            <Input id="up-name" {...form.register("display_name")} />
          </Field>
          <Field
            label="Role"
            htmlFor="up-role"
            hint={
              isSelf
                ? "Demoting yourself logs you out of the admin shell on the next request."
                : undefined
            }
            error={form.formState.errors.role?.message}
          >
            <Select id="up-role" {...form.register("role")}>
              <option value="regular">Regular</option>
              <option value="platform_admin">Platform admin</option>
            </Select>
          </Field>
          {serverError ? (
            <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {serverError}
            </div>
          ) : null}
          {savedNotice ? (
            <div className="rounded-md border border-emerald-300 bg-emerald-50 p-2 text-xs text-emerald-700 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
              {savedNotice}
            </div>
          ) : null}
          <div className="flex justify-end">
            <Button
              type="submit"
              disabled={update.isPending || !form.formState.isDirty}
            >
              {update.isPending ? "Saving…" : "Save"}
            </Button>
          </div>
        </form>
      </CardBody>

      <Dialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title="Change your own role?"
        description="You are demoting yourself from platform_admin. The new role takes effect immediately and you will lose access to admin pages."
      >
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setConfirmOpen(false)}>
            Cancel
          </Button>
          <Button
            variant="danger"
            onClick={() => {
              setConfirmOpen(false);
              if (pendingValues) {
                void doSave(pendingValues);
                setPendingValues(null);
              }
            }}
          >
            Yes, change my role
          </Button>
        </div>
      </Dialog>
    </Card>
  );
}

function EmailCard({
  userID,
  initialEmail,
  isSelf,
}: {
  userID: string;
  initialEmail: string;
  isSelf: boolean;
}) {
  const update = useUpdateUser();
  const [serverError, setServerError] = useState<string | null>(null);
  const [savedNotice, setSavedNotice] = useAutoDismiss();
  const [confirmOpen, setConfirmOpen] = useState(false);
  const [pendingValues, setPendingValues] = useState<EmailValues | null>(null);

  const form = useForm<EmailValues>({
    resolver: zodResolver(emailSchema),
    defaultValues: { email: initialEmail },
  });

  // Key on userID, not on the email value (see ProfileCard).
  useEffect(() => {
    form.reset({ email: initialEmail });
  }, [userID]); // eslint-disable-line react-hooks/exhaustive-deps

  function onSubmit(values: EmailValues) {
    setServerError(null);
    setSavedNotice(null);
    if (isSelf) {
      setPendingValues(values);
      setConfirmOpen(true);
      return;
    }
    void doSave(values);
  }

  async function doSave(values: EmailValues) {
    try {
      await update.mutateAsync({
        id: userID,
        body: { email: values.email },
      });
      form.reset(values);
      setSavedNotice(
        "Email updated. The user's existing sessions were revoked.",
      );
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("A user with that email already exists.");
          return;
        }
        setServerError(err.message || "Could not save.");
        return;
      }
      setServerError("Could not save. Network error?");
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Email</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          The email is the user's login identifier. Changing it does not
          notify the user.
        </p>
      </CardHeader>
      <CardBody>
        <form
          className="flex flex-col gap-3"
          onSubmit={form.handleSubmit(onSubmit)}
          noValidate
        >
          <Field
            label="Email"
            htmlFor="ue-email"
            error={form.formState.errors.email?.message}
          >
            <Input id="ue-email" type="email" {...form.register("email")} />
          </Field>
          {serverError ? (
            <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {serverError}
            </div>
          ) : null}
          {savedNotice ? (
            <div className="rounded-md border border-emerald-300 bg-emerald-50 p-2 text-xs text-emerald-700 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
              {savedNotice}
            </div>
          ) : null}
          <div className="flex justify-end">
            <Button
              type="submit"
              disabled={update.isPending || !form.formState.isDirty}
            >
              {update.isPending ? "Saving…" : "Update email"}
            </Button>
          </div>
        </form>
      </CardBody>

      <Dialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title="Change your own email?"
        description="The new email becomes your login identifier on the next sign-in. Make sure you can still receive mail there."
      >
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setConfirmOpen(false)}>
            Cancel
          </Button>
          <Button
            variant="danger"
            onClick={() => {
              setConfirmOpen(false);
              if (pendingValues) {
                void doSave(pendingValues);
                setPendingValues(null);
              }
            }}
          >
            Yes, change my email
          </Button>
        </div>
      </Dialog>
    </Card>
  );
}

function StatusCard({
  userID,
  status,
  email,
  isSelf,
}: {
  userID: string;
  status: "active" | "disabled";
  email: string;
  isSelf: boolean;
}) {
  const update = useUpdateUser();
  const [serverError, setServerError] = useState<string | null>(null);
  const [confirmOpen, setConfirmOpen] = useState(false);

  const target = status === "active" ? "disabled" : "active";
  const isDisabling = target === "disabled";

  async function doFlip() {
    setServerError(null);
    try {
      await update.mutateAsync({
        id: userID,
        body: { status: target },
      });
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 422) {
          setServerError(
            err.message ||
              "Could not change status (last platform admin? refresh and check).",
          );
          return;
        }
        setServerError(err.message || "Could not change status.");
        return;
      }
      setServerError("Could not change status. Network error?");
    }
  }

  function onClick() {
    // Disabling is destructive (revokes sessions, auto-rejects
    // pending claims, blocks future sign-in). Always confirm,
    // whether self or other. Enabling is benign — fire directly.
    if (isDisabling) {
      setConfirmOpen(true);
      return;
    }
    void doFlip();
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Account status</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          {status === "active"
            ? "Disabling revokes all active sessions and blocks future sign-in."
            : "Enabling lets the user sign in again. Their existing password is unchanged."}
        </p>
      </CardHeader>
      <CardBody>
        {serverError ? (
          <div className="mb-3 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {serverError}
          </div>
        ) : null}
        <div className="flex items-center justify-between gap-3">
          <div className="flex items-center gap-2 text-sm">
            Currently{" "}
            <Pill tone={status === "active" ? "success" : "warning"}>
              {humanizeUserStatus(status)}
            </Pill>
          </div>
          <Button
            variant={isDisabling ? "danger" : "primary"}
            onClick={onClick}
            disabled={update.isPending}
          >
            {update.isPending
              ? "Saving…"
              : isDisabling
                ? "Disable account"
                : "Enable account"}
          </Button>
        </div>
      </CardBody>

      <Dialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={isSelf ? "Disable your own account?" : `Disable ${email}?`}
        description={
          isSelf
            ? "Your active session will be revoked and you will be signed out. The system refuses to disable you if you are the last active platform admin."
            : "Their active sessions will be revoked, any pending device claims they hold will be auto-rejected, and they will not be able to sign back in until you re-enable the account."
        }
      >
        <div className="flex justify-end gap-2">
          <Button variant="secondary" onClick={() => setConfirmOpen(false)}>
            Cancel
          </Button>
          <Button
            variant="danger"
            onClick={() => {
              setConfirmOpen(false);
              void doFlip();
            }}
          >
            {isSelf ? "Yes, disable me" : "Disable account"}
          </Button>
        </div>
      </Dialog>
    </Card>
  );
}

function PasswordCard({
  userID,
  email,
  isSelf,
}: {
  userID: string;
  email: string;
  isSelf: boolean;
}) {
  const reset = useResetUserPassword();
  const [open, setOpen] = useState(false);
  const [serverError, setServerError] = useState<string | null>(null);
  const [savedNotice, setSavedNotice] = useAutoDismiss(6000);

  const form = useForm<PasswordValues>({
    resolver: zodResolver(passwordSchema),
    defaultValues: { new_password: "" },
  });

  async function onSubmit(values: PasswordValues) {
    setServerError(null);
    try {
      await reset.mutateAsync({
        id: userID,
        body: { new_password: values.new_password },
      });
      setSavedNotice(
        isSelf
          ? "Password reset. Your other sessions were revoked."
          : `Password reset for ${email}. Their existing sessions were revoked.`,
      );
      form.reset({ new_password: "" });
      setOpen(false);
    } catch (err) {
      if (err instanceof ApiError) {
        setServerError(err.message || "Could not reset password.");
        return;
      }
      setServerError("Could not reset password. Network error?");
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Password</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Sets the user's password directly. v1 has no email-based reset
          flow — communicate the new password out-of-band. Existing sessions
          for the target user are revoked.
        </p>
      </CardHeader>
      <CardBody>
        {savedNotice ? (
          <div className="mb-3 rounded-md border border-emerald-300 bg-emerald-50 p-2 text-xs text-emerald-700 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
            {savedNotice}
          </div>
        ) : null}
        <div className="flex justify-end">
          <Button
            variant="secondary"
            onClick={() => {
              setSavedNotice(null);
              setServerError(null);
              form.reset({ new_password: "" });
              setOpen(true);
            }}
          >
            Reset password
          </Button>
        </div>
      </CardBody>

      <Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next);
          if (!next) {
            setServerError(null);
            form.reset({ new_password: "" });
          }
        }}
        title={isSelf ? "Reset your own password?" : `Reset password for ${email}?`}
        description={
          isSelf
            ? "Your active sessions other than this one will be revoked. The new password takes effect immediately."
            : "All of the user's active sessions will be revoked. The new password takes effect immediately."
        }
      >
        <form
          className="flex flex-col gap-3"
          onSubmit={form.handleSubmit(onSubmit)}
          noValidate
        >
          <Field
            label="New password"
            htmlFor="up-pw"
            hint="Minimum 12 characters."
            error={form.formState.errors.new_password?.message}
          >
            <PasswordInput
              id="up-pw"
              autoComplete="new-password"
              {...form.register("new_password")}
            />
          </Field>
          {serverError ? (
            <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {serverError}
            </div>
          ) : null}
          <div className="flex justify-end gap-2">
            <Button
              variant="secondary"
              type="button"
              onClick={() => setOpen(false)}
            >
              Cancel
            </Button>
            <Button type="submit" variant="danger" disabled={reset.isPending}>
              {reset.isPending ? "Saving…" : "Set new password"}
            </Button>
          </div>
        </form>
      </Dialog>
    </Card>
  );
}

import { useEffect, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useAuth } from "../lib/auth/hooks";
import { useSelfPassword, useSelfUpdate } from "../lib/queries/users";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input } from "../lib/ui/Input";
import { PasswordInput } from "../lib/ui/PasswordInput";
import { Pill } from "../lib/ui/Status";
import { useAutoDismiss } from "../lib/ui/useAutoDismiss";
import { ApiError } from "../lib/api/client";
import { humanizeUserRole } from "../lib/format";

// MyProfilePage is the self-service counterpart to /users/:id.
// Scope is narrower because the SPA enforces what the backend
// also enforces: only display_name and password are self-editable.
// Email is admin-only in v1 because changing the login identifier
// needs out-of-band coordination an authenticated session can't
// safely provide alone (a hijacker would otherwise rotate the
// account out from under the legitimate user).

const profileSchema = z.object({
  display_name: z.string().min(1, "Display name is required"),
});
type ProfileValues = z.infer<typeof profileSchema>;

const passwordSchema = z
  .object({
    current_password: z.string().min(1, "Required"),
    new_password: z.string().min(12, "At least 12 characters"),
    confirm_password: z.string(),
  })
  .refine((v) => v.new_password === v.confirm_password, {
    message: "New password and confirmation do not match",
    path: ["confirm_password"],
  });
type PasswordValues = z.infer<typeof passwordSchema>;

export function MyProfilePage() {
  const { user } = useAuth();

  if (!user) {
    return null;
  }

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Your account</CardTitle>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span className="font-mono text-slate-700 dark:text-slate-300">
              {user.email}
            </span>
            <Pill tone={user.role === "platform_admin" ? "warning" : "neutral"}>
              {humanizeUserRole(user.role)}
            </Pill>
          </div>
          <p className="mt-2 text-xs text-slate-500 dark:text-slate-400">
            To change your email, ask a platform admin — email is the login
            identifier and v1 keeps that change admin-only on purpose.
          </p>
        </CardBody>
      </Card>

      <ProfileCard initial={{ display_name: user.display_name }} />
      <PasswordCard />
    </div>
  );
}

function ProfileCard({ initial }: { initial: { display_name: string } }) {
  const update = useSelfUpdate();
  const [serverError, setServerError] = useState<string | null>(null);
  const [savedNotice, setSavedNotice] = useAutoDismiss();

  const form = useForm<ProfileValues>({
    resolver: zodResolver(profileSchema),
    defaultValues: { display_name: initial.display_name },
  });

  // Initialise once; subsequent /auth/me refetches must not
  // clobber the user's in-progress edits.
  useEffect(() => {
    form.reset({ display_name: initial.display_name });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  async function onSubmit(values: ProfileValues) {
    setServerError(null);
    try {
      await update.mutateAsync({ display_name: values.display_name });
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
          Your display name appears in audit events and on devices you own.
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
            htmlFor="mp-name"
            error={form.formState.errors.display_name?.message}
          >
            <Input id="mp-name" {...form.register("display_name")} />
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
    </Card>
  );
}

function PasswordCard() {
  const password = useSelfPassword();
  const navigate = useNavigate();
  const { refresh } = useAuth();
  const [serverError, setServerError] = useState<string | null>(null);

  const form = useForm<PasswordValues>({
    resolver: zodResolver(passwordSchema),
    defaultValues: {
      current_password: "",
      new_password: "",
      confirm_password: "",
    },
  });

  async function onSubmit(values: PasswordValues) {
    setServerError(null);
    try {
      await password.mutateAsync({
        current_password: values.current_password,
        new_password: values.new_password,
      });
      // The server revoked every session including this one. Pull
      // /auth/me — it will 401 and trigger the global handler that
      // clears AuthProvider state — then send the user to the
      // login page. The form is cleared on the way out.
      form.reset({
        current_password: "",
        new_password: "",
        confirm_password: "",
      });
      await refresh();
      navigate("/login", { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 422) {
          setServerError(err.message || "Current password is incorrect.");
          return;
        }
        setServerError(err.message || "Could not change password.");
        return;
      }
      setServerError("Could not change password. Network error?");
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Password</CardTitle>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Changing your password signs you out of every device, including this
          one. You will need to sign back in with the new password.
        </p>
      </CardHeader>
      <CardBody>
        <form
          className="flex flex-col gap-3"
          onSubmit={form.handleSubmit(onSubmit)}
          noValidate
        >
          <Field
            label="Current password"
            htmlFor="mp-pw-cur"
            error={form.formState.errors.current_password?.message}
          >
            <PasswordInput
              id="mp-pw-cur"
              autoComplete="current-password"
              {...form.register("current_password")}
            />
          </Field>
          <Field
            label="New password"
            htmlFor="mp-pw-new"
            hint="Minimum 12 characters."
            error={form.formState.errors.new_password?.message}
          >
            <PasswordInput
              id="mp-pw-new"
              autoComplete="new-password"
              {...form.register("new_password")}
            />
          </Field>
          <Field
            label="Confirm new password"
            htmlFor="mp-pw-conf"
            error={form.formState.errors.confirm_password?.message}
          >
            <PasswordInput
              id="mp-pw-conf"
              autoComplete="new-password"
              {...form.register("confirm_password")}
            />
          </Field>
          {serverError ? (
            <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {serverError}
            </div>
          ) : null}
          <div className="flex justify-end">
            <Button type="submit" disabled={password.isPending}>
              {password.isPending ? "Saving…" : "Change password"}
            </Button>
          </div>
        </form>
      </CardBody>
    </Card>
  );
}

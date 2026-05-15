import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useLocation, useNavigate } from "react-router-dom";
import { useAuth } from "../lib/auth/hooks";
import { isAccessible, roleHome } from "../lib/auth/routes";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useBranding } from "../lib/queries/branding";
import { Field, Input } from "../lib/ui/Input";
import { PasswordInput } from "../lib/ui/PasswordInput";
import { ApiError } from "../lib/api/client";

const schema = z.object({
  email: z.string().email("Enter a valid email"),
  password: z.string().min(1, "Password is required"),
  remember_me: z.boolean().optional(),
});

type FormValues = z.infer<typeof schema>;

export function LoginPage() {
  const { login, status, user } = useAuth();
  const { branding } = useBranding();
  const navigate = useNavigate();
  const location = useLocation();
  const [serverError, setServerError] = useState<string | null>(null);

  const { adminOrganizationIDs } = useAuth();

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: { email: "", password: "", remember_me: false },
  });

  useEffect(() => {
    if (status === "authenticated" && user) {
      const access = { role: user.role, adminOrganizationIDs };
      const from = (location.state as { from?: string } | null)?.from;
      const dest = isAccessible(from, access) ? from! : roleHome(access);
      navigate(dest, { replace: true });
    }
  }, [status, user, adminOrganizationIDs, location.state, navigate]);

  async function onSubmit(values: FormValues) {
    setServerError(null);
    try {
      const result = await login({
        email: values.email,
        password: values.password,
        remember_me: values.remember_me,
      });
      // The login response carries admin_organization_ids itself,
      // so an org-admin lands on /devices and a platform admin on
      // /overview without waiting for the /auth/me round-trip.
      // The useEffect above also redirects on the next render; we
      // navigate here too so a returning user gets the redirect on
      // the same tick they submitted, with no flicker.
      navigate(
        roleHome({
          role: result.user.role,
          adminOrganizationIDs: result.adminOrganizationIDs,
        }),
        { replace: true },
      );
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 401) {
          setServerError("Invalid email or password.");
          return;
        }
        // The server collapses disabled accounts to 401 so the
        // login form can't enumerate them. Any non-401 response
        // here is genuinely unexpected — surface it verbatim.
        setServerError(err.message || "Sign in failed.");
        return;
      }
      setServerError("Sign in failed. Check your network connection.");
    }
  }

  const useBundledMark = !branding.logo_url && branding.product_name === "";

  return (
    <div className="flex min-h-screen items-center justify-center bg-slate-50 p-4 dark:bg-slate-950">
      <div className="flex w-full max-w-sm flex-col items-center gap-6">
        {/* Wordmark above the card so the brand reads first.
            Three-tier fallback mirrors BrandLogo. */}
        <div className="flex items-center gap-2">
          {branding.logo_url ? (
            <img
              src={branding.logo_url}
              alt={branding.product_name}
              className="h-8 w-auto"
              onError={(e) => {
                (e.currentTarget as HTMLImageElement).style.display = "none";
              }}
            />
          ) : useBundledMark ? (
            <img
              src="/mender-logo.svg"
              alt="Mender"
              className="h-8 w-auto"
              onError={(e) => {
                (e.currentTarget as HTMLImageElement).style.display = "none";
              }}
            />
          ) : (
            <span className="font-display text-xl font-bold tracking-tight text-ink dark:text-slate-100">
              {branding.product_name}
            </span>
          )}
        </div>
        <Card className="w-full">
        <CardHeader>
          <CardTitle>Sign in</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Use your platform credentials to continue.
          </p>
        </CardHeader>
        <CardBody>
          <form className="flex flex-col gap-3" onSubmit={handleSubmit(onSubmit)} noValidate>
            <Field label="Email" htmlFor="email" error={errors.email?.message}>
              <Input
                id="email"
                type="email"
                autoComplete="username"
                autoFocus
                {...register("email")}
              />
            </Field>
            <Field label="Password" htmlFor="password" error={errors.password?.message}>
              <PasswordInput
                id="password"
                autoComplete="current-password"
                {...register("password")}
              />
            </Field>
            <label className="flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300">
              <input
                type="checkbox"
                className="h-4 w-4 rounded border-slate-300 text-brand focus:ring-brand dark:border-slate-700 dark:bg-slate-900"
                {...register("remember_me")}
              />
              Keep me signed in for 30 days
            </label>
            {serverError ? (
              <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
                {serverError}
              </div>
            ) : null}
            <Button type="submit" disabled={isSubmitting}>
              {isSubmitting ? "Signing in…" : "Sign in"}
            </Button>
          </form>
        </CardBody>
        </Card>
      </div>
    </div>
  );
}

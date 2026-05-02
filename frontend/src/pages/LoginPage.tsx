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
});

type FormValues = z.infer<typeof schema>;

export function LoginPage() {
  const { login, status, user } = useAuth();
  const { branding } = useBranding();
  const navigate = useNavigate();
  const location = useLocation();
  const [serverError, setServerError] = useState<string | null>(null);

  const {
    register,
    handleSubmit,
    formState: { errors, isSubmitting },
  } = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: { email: "", password: "" },
  });

  useEffect(() => {
    if (status === "authenticated" && user) {
      const from = (location.state as { from?: string } | null)?.from;
      const dest = isAccessible(from, user.role) ? from! : roleHome(user.role);
      navigate(dest, { replace: true });
    }
  }, [status, user, location.state, navigate]);

  async function onSubmit(values: FormValues) {
    setServerError(null);
    try {
      const u = await login(values);
      navigate(roleHome(u.role), { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 401) {
          setServerError("Invalid email or password.");
          return;
        }
        if (err.status === 403) {
          setServerError("This account is disabled.");
          return;
        }
        setServerError(err.message || "Sign in failed.");
        return;
      }
      setServerError("Sign in failed. Check your network connection.");
    }
  }

  return (
    <div className="flex min-h-screen items-center justify-center bg-slate-100 p-4 dark:bg-slate-950">
      <Card className="w-full max-w-sm">
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            {branding.logo_url ? (
              <img
                src={branding.logo_url}
                alt=""
                aria-hidden
                className="h-6 w-auto"
                onError={(e) => {
                  (e.currentTarget as HTMLImageElement).style.display = "none";
                }}
              />
            ) : null}
            <span>{branding.product_name}</span>
          </CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">Sign in to continue.</p>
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
  );
}

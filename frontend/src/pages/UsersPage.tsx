import { useState } from "react";
import { Link } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useCreateUser, useListUsers } from "../lib/queries/users";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input, Select } from "../lib/ui/Input";
import { PasswordInput } from "../lib/ui/PasswordInput";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { copyToClipboard } from "../lib/ui/clipboard";
import { Td, Th } from "../lib/ui/Table";
import { useDebouncedValue } from "../lib/ui/useDebouncedValue";
import { ApiError } from "../lib/api/client";
import type { UserRole } from "../lib/api/types";
import { formatTimestamp, humanizeUserRole, humanizeUserStatus } from "../lib/format";

const createSchema = z.object({
  email: z.string().email("Enter a valid email"),
  display_name: z.string().min(1, "Display name is required"),
  role: z.enum(["platform_admin", "regular"]),
  initial_password: z.string().min(12, "At least 12 characters"),
});

type CreateValues = z.infer<typeof createSchema>;

export function UsersPage() {
  const [search, setSearch] = useState("");
  const [role, setRole] = useState<UserRole | "">("");
  const debouncedSearch = useDebouncedValue(search);

  const list = useListUsers({
    q: debouncedSearch || undefined,
    role: role || undefined,
    page_size: 50,
  });

  const create = useCreateUser();
  const [serverError, setServerError] = useState<string | null>(null);
  // After create, surface the email + password the admin set so
  // they can copy it out-of-band before the form clears. v1 has
  // no welcome-email flow; without this readback the admin has
  // to remember exactly what they typed.
  const [lastCreated, setLastCreated] = useState<{
    email: string;
    password: string;
  } | null>(null);
  const [copyState, setCopyState] = useState<"idle" | "copied" | "failed">("idle");

  const form = useForm<CreateValues>({
    resolver: zodResolver(createSchema),
    defaultValues: { email: "", display_name: "", role: "regular", initial_password: "" },
  });

  async function onCreate(values: CreateValues) {
    setServerError(null);
    setLastCreated(null);
    setCopyState("idle");
    try {
      const u = await create.mutateAsync(values);
      setLastCreated({ email: u.email, password: values.initial_password });
      form.reset({ email: "", display_name: "", role: "regular", initial_password: "" });
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("A user with that email already exists.");
          return;
        }
        setServerError(err.message || "Could not create user.");
        return;
      }
      setServerError("Could not create user. Network error?");
    }
  }

  async function onCopyPassword() {
    if (!lastCreated) return;
    try {
      await copyToClipboard(lastCreated.password);
      setCopyState("copied");
    } catch {
      setCopyState("failed");
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Users</CardTitle>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[16rem] flex-1">
              <Field label="Search" htmlFor="u-search">
                <Input
                  id="u-search"
                  placeholder="email or name…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </Field>
            </div>
            <div className="w-44">
              <Field label="Role" htmlFor="u-role">
                <Select
                  id="u-role"
                  value={role}
                  onChange={(e) => setRole(e.target.value as UserRole | "")}
                >
                  <option value="">Any</option>
                  <option value="platform_admin">Platform admin</option>
                  <option value="regular">Regular</option>
                </Select>
              </Field>
            </div>
          </div>
        </CardBody>
      </Card>

      <div className="grid gap-4 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardBody className="p-0">
            {list.isLoading ? (
              <StatePanel kind="loading" />
            ) : list.isError ? (
              <StatePanel kind="error" error={list.error} message="Failed to load users." />
            ) : !list.data?.items.length ? (
              <StatePanel kind="empty" message="No users matched." />
            ) : (
              <div className="overflow-x-auto">
                <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                  <thead className="bg-slate-50 dark:bg-slate-950">
                    <tr>
                      <Th>Email</Th>
                      <Th>Name</Th>
                      <Th>Role</Th>
                      <Th>Status</Th>
                      <Th>Last login</Th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                    {list.data.items.map((u) => (
                      <tr key={u.id} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                        <Td>
                          <Link
                            to={`/users/${u.id}`}
                            className="text-brand hover:underline"
                          >
                            {u.email}
                          </Link>
                        </Td>
                        <Td>{u.display_name}</Td>
                        <Td>
                          <Pill tone={u.role === "platform_admin" ? "warning" : "neutral"}>
                            {humanizeUserRole(u.role)}
                          </Pill>
                        </Td>
                        <Td>
                          <Pill tone={u.status === "active" ? "success" : "warning"}>
                            {humanizeUserStatus(u.status)}
                          </Pill>
                        </Td>
                        <Td>
                          <span className="font-mono text-xs">
                            {u.last_login_at ? formatTimestamp(u.last_login_at) : "Never"}
                          </span>
                        </Td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </CardBody>
        </Card>

        <Card>
          <CardHeader>
            <CardTitle>Create user</CardTitle>
            <p className="text-xs text-slate-500 dark:text-slate-400">
              The initial password is set inline; welcome-email flow arrives in a later slice.
            </p>
          </CardHeader>
          <CardBody>
            <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onCreate)} noValidate>
              <Field
                label="Email"
                htmlFor="cu-email"
                error={form.formState.errors.email?.message}
              >
                <Input id="cu-email" type="email" {...form.register("email")} />
              </Field>
              <Field
                label="Display name"
                htmlFor="cu-name"
                error={form.formState.errors.display_name?.message}
              >
                <Input id="cu-name" {...form.register("display_name")} />
              </Field>
              <Field
                label="Role"
                htmlFor="cu-role"
                error={form.formState.errors.role?.message}
              >
                <Select id="cu-role" {...form.register("role")}>
                  <option value="regular">Regular</option>
                  <option value="platform_admin">Platform admin</option>
                </Select>
              </Field>
              <Field
                label="Initial password"
                htmlFor="cu-pw"
                hint="Minimum 12 characters."
                error={form.formState.errors.initial_password?.message}
              >
                <PasswordInput id="cu-pw" {...form.register("initial_password")} />
              </Field>
              {serverError ? (
                <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
                  {serverError}
                </div>
              ) : null}
              {lastCreated ? (
                <div className="flex flex-col gap-2 rounded-md border border-emerald-300 bg-emerald-50 p-3 text-xs text-emerald-800 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-200">
                  <div className="font-medium">
                    Created {lastCreated.email}.
                  </div>
                  <div>
                    Send the user this password out-of-band — it&rsquo;s the
                    last time the SPA will show it.
                  </div>
                  <div className="flex items-center gap-2">
                    <code className="flex-1 rounded border border-emerald-300 bg-white/60 px-2 py-1 font-mono text-xs text-emerald-900 dark:border-emerald-800 dark:bg-emerald-950 dark:text-emerald-100 break-all">
                      {lastCreated.password}
                    </code>
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      onClick={() => void onCopyPassword()}
                    >
                      {copyState === "copied"
                        ? "Copied"
                        : copyState === "failed"
                          ? "Copy failed"
                          : "Copy"}
                    </Button>
                  </div>
                  <div className="flex justify-end">
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        setLastCreated(null);
                        setCopyState("idle");
                      }}
                    >
                      Dismiss
                    </Button>
                  </div>
                </div>
              ) : null}
              <Button type="submit" disabled={form.formState.isSubmitting}>
                {form.formState.isSubmitting ? "Creating…" : "Create user"}
              </Button>
            </form>
          </CardBody>
        </Card>
      </div>
    </div>
  );
}

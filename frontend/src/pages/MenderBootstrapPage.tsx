import { useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { usePersistMenderPAT, useProbeMender } from "../lib/queries/mender";
import { useSystemConfig } from "../lib/queries/sysconfig";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import type { MenderProbeResponse } from "../lib/api/types";
import { ApiError } from "../lib/api/client";

const schema = z.object({
  server_url: z.string().url("Use the full https:// URL"),
  pat: z.string().min(20, "Pasted PAT looks too short"),
});

type FormValues = z.infer<typeof schema>;

export function MenderBootstrapPage() {
  const cfg = useSystemConfig();
  const probe = useProbeMender();
  const persist = usePersistMenderPAT();

  const [probeResult, setProbeResult] = useState<MenderProbeResponse | null>(null);
  const [persistError, setPersistError] = useState<string | null>(null);
  const [persistOK, setPersistOK] = useState(false);

  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      server_url: cfg.data?.mender.server_url ?? "https://hosted.mender.io",
      pat: "",
    },
  });

  async function onProbe(values: FormValues) {
    setProbeResult(null);
    setPersistError(null);
    setPersistOK(false);
    try {
      const res = await probe.mutateAsync(values);
      setProbeResult(res);
    } catch (err) {
      setProbeResult({
        reachable: false,
        errors: [(err as Error).message ?? "Probe failed."],
      });
    }
  }

  async function onPersist() {
    const values = form.getValues();
    const ok = await form.trigger();
    if (!ok) return;
    setPersistError(null);
    setPersistOK(false);
    try {
      await persist.mutateAsync(values);
      setPersistOK(true);
      form.setValue("pat", "");
    } catch (err) {
      if (err instanceof ApiError) {
        setPersistError(err.message || "Could not persist PAT.");
        return;
      }
      setPersistError("Could not persist PAT.");
    }
  }

  return (
    <div className="grid gap-4 lg:grid-cols-3">
      <Card className="lg:col-span-2">
        <CardHeader>
          <CardTitle>Configure Mender Server</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Probe verifies the URL and PAT against <code>/useradm/users/me</code>. Persist
            stores the PAT (encrypted at rest) and marks the system config as Mender-ready.
          </p>
        </CardHeader>
        <CardBody>
          <form
            className="flex flex-col gap-3"
            onSubmit={form.handleSubmit(onProbe)}
            noValidate
          >
            <Field
              label="Server URL"
              htmlFor="m-url"
              error={form.formState.errors.server_url?.message}
            >
              <Input id="m-url" {...form.register("server_url")} placeholder="https://hosted.mender.io" />
            </Field>
            <Field
              label="Personal access token"
              htmlFor="m-pat"
              error={form.formState.errors.pat?.message}
              hint="The PAT JWT minted in Mender → Settings → Personal access tokens. Stored encrypted; never shown again."
            >
              <Input
                id="m-pat"
                type="password"
                autoComplete="off"
                {...form.register("pat")}
              />
            </Field>
            <div className="flex gap-2">
              <Button type="submit" variant="secondary" disabled={probe.isPending}>
                {probe.isPending ? "Probing…" : "Probe connection"}
              </Button>
              <Button
                type="button"
                disabled={persist.isPending || !probeResult?.reachable}
                onClick={onPersist}
                title={
                  probeResult?.reachable
                    ? "Persist the PAT"
                    : "Probe must succeed before persisting"
                }
              >
                {persist.isPending ? "Saving…" : "Persist PAT"}
              </Button>
            </div>
            {persistError ? (
              <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
                {persistError}
              </div>
            ) : null}
            {persistOK ? (
              <div className="rounded-md border border-emerald-300 bg-emerald-50 p-2 text-xs text-emerald-700 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-300">
                PAT saved. The worker will pick it up on its next sync (or after a restart).
              </div>
            ) : null}
          </form>
        </CardBody>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Probe result</CardTitle>
        </CardHeader>
        <CardBody className="flex flex-col gap-2 text-sm">
          {!probeResult ? (
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Run a probe to see tenant identity and plan.
            </p>
          ) : (
            <>
              <Row
                label="Reachable"
                value={
                  <Pill tone={probeResult.reachable ? "success" : "danger"}>
                    {probeResult.reachable ? "yes" : "no"}
                  </Pill>
                }
              />
              {probeResult.identity ? (
                <Row label="User" value={probeResult.identity.email} />
              ) : null}
              {probeResult.tenant_id ? (
                <Row label="Tenant" value={<span className="font-mono text-xs">{probeResult.tenant_id}</span>} />
              ) : null}
              {probeResult.plan ? <Row label="Plan" value={probeResult.plan} /> : null}
              {probeResult.addons?.length ? (
                <Row label="Add-ons" value={probeResult.addons.join(", ")} />
              ) : null}
              {probeResult.errors?.length ? (
                <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
                  {probeResult.errors.join(" · ")}
                </div>
              ) : null}
            </>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

function Row({ label, value }: { label: string; value: React.ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-3 border-b border-slate-100 pb-1 last:border-b-0 dark:border-slate-800">
      <span className="text-xs uppercase tracking-wide text-slate-500">{label}</span>
      <span className="text-sm">{value}</span>
    </div>
  );
}

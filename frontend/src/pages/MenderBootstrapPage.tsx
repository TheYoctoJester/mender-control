import { useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useLatestWebhookDelivery } from "../lib/queries/audit";
import { usePersistMenderPAT, useProbeMender, useRotateWebhookSecret } from "../lib/queries/mender";
import { useSystemConfig } from "../lib/queries/sysconfig";
import { formatTimestamp } from "../lib/format";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import { copyToClipboard } from "../lib/ui/clipboard";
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
                PAT saved. A device sync was enqueued automatically — open the{" "}
                <strong>Devices</strong> page in a moment to see the cache populate. Use{" "}
                <em>Sync now</em> there if you need another fetch.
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

      <Card className="lg:col-span-3">
        <CardHeader>
          <CardTitle>Webhook secret</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Mender Server signs each delivery with this shared secret (HMAC-SHA256 in
            <code> X-Men-Signature</code>). Rotate to generate a new one — copy the value
            once; it cannot be retrieved later. Then paste it into Mender → Settings →
            Webhooks for this tenant.
          </p>
        </CardHeader>
        <CardBody>
          <WebhookSecretSection />
        </CardBody>
      </Card>
    </div>
  );
}

function WebhookSecretSection() {
  const cfg = useSystemConfig();
  const rotate = useRotateWebhookSecret();
  // Only poll once a webhook secret has been generated — there's
  // nothing to confirm before then, and the refetchInterval would
  // otherwise hit the audit log every 30s for no signal.
  const latestWebhook = useLatestWebhookDelivery(cfg.data?.mender.webhook_configured ?? false);
  const [revealed, setRevealed] = useState<{ secret: string; rotatedAt: string } | null>(null);
  const [copyOK, setCopyOK] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onRotate() {
    setError(null);
    setCopyOK(false);
    try {
      const res = await rotate.mutateAsync();
      setRevealed({ secret: res.secret, rotatedAt: res.rotated_at });
    } catch (err) {
      setError((err as Error).message ?? "Could not rotate webhook secret.");
    }
  }

  async function onCopy() {
    if (!revealed) return;
    try {
      await copyToClipboard(revealed.secret);
      setCopyOK(true);
    } catch {
      setError("Could not copy to clipboard. Select the value and copy manually.");
    }
  }

  const latest = latestWebhook.data?.items[0];
  return (
    <div className="flex flex-col gap-3 text-sm">
      <div className="flex items-center justify-between gap-3">
        <div className="text-xs text-slate-500 dark:text-slate-400">
          {cfg.data?.mender.webhook_configured
            ? "A secret is currently configured. Rotating replaces it."
            : "No secret is configured. Rotating generates the first one."}
        </div>
        <Button onClick={onRotate} disabled={rotate.isPending}>
          {rotate.isPending
            ? "Rotating…"
            : cfg.data?.mender.webhook_configured
              ? "Rotate secret"
              : "Generate secret"}
        </Button>
      </div>

      {/* Closed-loop confirmation: did Mender actually start
          delivering signed events? Polls the audit log for the
          most recent device.event_received row. */}
      <div className="flex flex-wrap items-baseline justify-between gap-3 rounded-md border border-slate-200 bg-slate-50 p-3 text-xs dark:border-slate-800 dark:bg-slate-950">
        <div>
          <div className="font-medium text-slate-700 dark:text-slate-200">Last delivery</div>
          <div className="mt-1 text-slate-500 dark:text-slate-400">
            {latest ? (
              <>
                <span className="font-mono">{formatTimestamp(latest.occurred_at)}</span>
                {typeof latest.metadata?.event_type === "string" ? (
                  <>
                    {" "}· <code className="font-mono">{String(latest.metadata.event_type)}</code>
                  </>
                ) : null}
              </>
            ) : cfg.data?.mender.webhook_configured ? (
              "No deliveries yet. Paste the rotated secret into Mender → Settings → Webhooks; the next device event lands here."
            ) : (
              "Generate a secret first, then paste it into Mender's webhook config."
            )}
          </div>
        </div>
        {latest ? <Pill tone="success">verified</Pill> : null}
      </div>

      {error ? (
        <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
          {error}
        </div>
      ) : null}

      {revealed ? (
        <div className="flex flex-col gap-2 rounded-md border border-amber-300 bg-amber-50 p-3 text-xs dark:border-amber-900 dark:bg-amber-950">
          <p className="font-medium text-amber-900 dark:text-amber-100">
            Copy this value now — it will not be shown again.
          </p>
          <code className="block break-all rounded bg-white p-2 font-mono text-xs text-slate-900 dark:bg-slate-950 dark:text-slate-100">
            {revealed.secret}
          </code>
          <div className="flex items-center justify-between gap-3">
            <span className="text-amber-800 dark:text-amber-200">
              Rotated at {formatTimestamp(revealed.rotatedAt)}.
            </span>
            <Button size="sm" variant="secondary" onClick={onCopy}>
              {copyOK ? "Copied!" : "Copy to clipboard"}
            </Button>
          </div>
        </div>
      ) : null}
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

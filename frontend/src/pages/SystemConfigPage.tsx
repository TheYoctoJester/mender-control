import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useQueryClient } from "@tanstack/react-query";
import { usePatchSystemConfig, useSystemConfig, sysconfigKeys } from "../lib/queries/sysconfig";
import { brandingKey } from "../lib/queries/branding";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input } from "../lib/ui/Input";
import { ImageUploader } from "../lib/ui/ImageUploader";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp, humanizePATState } from "../lib/format";

const hexColor = z
  .string()
  .regex(/^#[0-9a-fA-F]{6}$/, "Use a 6-digit hex like #921267");

const schema = z.object({
  branding: z.object({
    primary_color: hexColor,
    secondary_color: hexColor,
    logo_url: z.string().url("Must be a URL").or(z.literal("")),
    product_name: z.string().min(1, "Required").max(128, "Max 128 characters"),
  }),
  operational: z.object({
    poll_base_interval_seconds: z.coerce.number().int().positive(),
    device_sync_interval_seconds: z.coerce.number().int().positive(),
    audit_retention_days: z.coerce.number().int().positive(),
    session_duration_seconds: z.coerce.number().int().positive(),
  }),
});

type FormValues = z.infer<typeof schema>;

const patStateTone = {
  valid: "success",
  expiring_soon: "warning",
  expiring_imminent: "warning",
  invalid: "danger",
  unconfigured: "neutral",
  unknown: "neutral",
} as const;

export function SystemConfigPage() {
  const qc = useQueryClient();
  const { data, isLoading, isError, error } = useSystemConfig();
  const patch = usePatchSystemConfig();
  const [savedAt, setSavedAt] = useState<Date | null>(null);
  const [serverError, setServerError] = useState<string | null>(null);

  const onLogoChanged = () => {
    void qc.invalidateQueries({ queryKey: sysconfigKeys.config });
    void qc.invalidateQueries({ queryKey: brandingKey });
  };

  const form = useForm<FormValues>({
    resolver: zodResolver(schema),
    defaultValues: undefined,
  });

  useEffect(() => {
    if (data) {
      form.reset({ branding: data.branding, operational: data.operational });
    }
  }, [data, form]);

  if (isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (isError || !data) {
    return <StatePanel kind="error" error={error} message="Failed to load system config." />;
  }

  async function onSave(values: FormValues) {
    setServerError(null);
    try {
      await patch.mutateAsync(values);
      setSavedAt(new Date());
    } catch (err) {
      setServerError((err as Error).message ?? "Save failed.");
    }
  }

  return (
    <div className="grid gap-4 lg:grid-cols-3">
      <Card className="lg:col-span-2">
        <CardHeader>
          <CardTitle>System config</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            The worker re-reads <code>device_sync_interval_seconds</code> only at startup;
            change it here, then restart <code>bin/worker</code> for the new cadence to take
            effect.
          </p>
        </CardHeader>
        <CardBody>
          <form className="grid gap-4 md:grid-cols-2" onSubmit={form.handleSubmit(onSave)}>
            <fieldset className="contents">
              <legend className="col-span-full text-sm font-semibold text-slate-700 dark:text-slate-300">
                Branding
              </legend>
              <Field
                label="Primary color"
                htmlFor="b-color"
                hint="CTA / brand-fill (mender magenta default)."
                error={form.formState.errors.branding?.primary_color?.message}
              >
                <div className="flex items-center gap-2">
                  <ColorSwatch
                    aria-label="Pick primary color"
                    value={form.watch("branding.primary_color")}
                    onChange={(v) =>
                      form.setValue("branding.primary_color", v, {
                        shouldDirty: true,
                        shouldValidate: true,
                      })
                    }
                  />
                  <Input id="b-color" {...form.register("branding.primary_color")} />
                </div>
              </Field>
              <Field
                label="Secondary color"
                htmlFor="b-color2"
                hint="Links / outlines (mender teal default)."
                error={form.formState.errors.branding?.secondary_color?.message}
              >
                <div className="flex items-center gap-2">
                  <ColorSwatch
                    aria-label="Pick secondary color"
                    value={form.watch("branding.secondary_color")}
                    onChange={(v) =>
                      form.setValue("branding.secondary_color", v, {
                        shouldDirty: true,
                        shouldValidate: true,
                      })
                    }
                  />
                  <Input id="b-color2" {...form.register("branding.secondary_color")} />
                </div>
              </Field>
              <Field
                label="Product name"
                htmlFor="b-name"
                error={form.formState.errors.branding?.product_name?.message}
              >
                <Input id="b-name" {...form.register("branding.product_name")} />
              </Field>
              <div className="md:col-span-2">
                <ImageUploader
                  label="Logo"
                  endpoint="/api/v1/system/branding-logo"
                  currentUrl={data.branding.logo_url || null}
                  maxEdgeHint={1024}
                  onChange={onLogoChanged}
                />
              </div>
              <Field
                label="Logo URL (external)"
                htmlFor="b-logo"
                hint="Alternative to uploading: point at an externally-hosted image. Uploading replaces whatever URL is set."
                error={form.formState.errors.branding?.logo_url?.message}
              >
                <Input id="b-logo" {...form.register("branding.logo_url")} placeholder="https://…" />
              </Field>
            </fieldset>

            <fieldset className="contents">
              <legend className="col-span-full mt-2 text-sm font-semibold text-slate-700 dark:text-slate-300">
                Operational
              </legend>
              <Field
                label="Device sync interval (s)"
                htmlFor="o-dsi"
                error={form.formState.errors.operational?.device_sync_interval_seconds?.message}
              >
                <Input
                  id="o-dsi"
                  type="number"
                  min={1}
                  {...form.register("operational.device_sync_interval_seconds")}
                />
              </Field>
              <Field
                label="Poll base interval (s)"
                htmlFor="o-pbi"
                error={form.formState.errors.operational?.poll_base_interval_seconds?.message}
              >
                <Input
                  id="o-pbi"
                  type="number"
                  min={1}
                  {...form.register("operational.poll_base_interval_seconds")}
                />
              </Field>
              <Field
                label="Audit retention (days)"
                htmlFor="o-ar"
                error={form.formState.errors.operational?.audit_retention_days?.message}
              >
                <Input
                  id="o-ar"
                  type="number"
                  min={1}
                  {...form.register("operational.audit_retention_days")}
                />
              </Field>
              <Field
                label="Session duration (s)"
                htmlFor="o-sd"
                error={form.formState.errors.operational?.session_duration_seconds?.message}
              >
                <Input
                  id="o-sd"
                  type="number"
                  min={60}
                  {...form.register("operational.session_duration_seconds")}
                />
              </Field>
            </fieldset>

            <div className="col-span-full flex items-center justify-between gap-3 pt-2">
              <div className="text-xs text-slate-500 dark:text-slate-400">
                {savedAt ? `Saved at ${formatTimestamp(savedAt)}.` : null}
                {serverError ? <span className="text-red-600">{serverError}</span> : null}
              </div>
              <Button type="submit" disabled={form.formState.isSubmitting || patch.isPending}>
                {patch.isPending ? "Saving…" : "Save changes"}
              </Button>
            </div>
          </form>
        </CardBody>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Mender Server</CardTitle>
        </CardHeader>
        <CardBody className="flex flex-col gap-2 text-sm">
          <Row label="Server URL" value={data.mender.server_url || "—"} mono />
          <Row
            label="PAT state"
            value={
              <Pill tone={patStateTone[data.mender.pat_state] ?? "neutral"}>
                {humanizePATState(data.mender.pat_state)}
              </Pill>
            }
          />
          <Row label="PAT expires at" value={formatTimestamp(data.mender.pat_expires_at)} mono />
          <Row
            label="Last verified"
            value={formatTimestamp(data.mender.pat_last_verified_at)}
            mono
          />
          <Row
            label="Webhook secret"
            value={data.mender.webhook_configured ? "Configured" : "Not configured"}
          />
          <p className="pt-2 text-xs text-slate-500 dark:text-slate-400">
            Configure or rotate the PAT on the dedicated <em>Mender bootstrap</em> page.
          </p>
        </CardBody>
      </Card>
    </div>
  );
}

function ColorSwatch({
  value,
  onChange,
  "aria-label": ariaLabel,
}: {
  value: string | undefined;
  onChange: (v: string) => void;
  "aria-label": string;
}) {
  const normalized = value && /^#[0-9a-fA-F]{6}$/.test(value) ? value.toLowerCase() : "#000000";
  return (
    <input
      type="color"
      aria-label={ariaLabel}
      value={normalized}
      onChange={(e) => onChange(e.target.value)}
      className="h-9 w-10 shrink-0 cursor-pointer rounded-md border border-slate-300 bg-white p-1 dark:border-slate-700 dark:bg-slate-900"
    />
  );
}

function Row({
  label,
  value,
  mono = false,
}: {
  label: string;
  value: React.ReactNode;
  mono?: boolean;
}) {
  return (
    <div className="flex items-baseline justify-between gap-3 border-b border-slate-100 pb-1 last:border-b-0 dark:border-slate-800">
      <span className="text-xs uppercase tracking-wide text-slate-500">{label}</span>
      <span className={mono ? "font-mono text-xs" : "text-sm"}>{value}</span>
    </div>
  );
}

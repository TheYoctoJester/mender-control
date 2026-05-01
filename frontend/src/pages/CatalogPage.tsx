import { useEffect, useState } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  useCreateCatalog,
  useDeleteCatalog,
  useListCatalog,
  useUpdateCatalog,
} from "../lib/queries/catalog";
import { useListMenderReleases } from "../lib/queries/menderReleases";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type { CatalogChannel, CatalogEntry } from "../lib/api/types";

const channelTone: Record<CatalogChannel, "neutral" | "success" | "warning"> = {
  stable: "success",
  beta: "warning",
  internal: "neutral",
};

const createSchema = z.object({
  name: z.string().min(1).max(256),
  mender_release_name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
  changelog: z.string().max(8192).optional().default(""),
  channel: z.enum(["stable", "beta", "internal"]),
  visible: z.boolean().default(true),
  device_types_csv: z.string().default(""),
  publish: z.boolean().default(false),
});

type CreateValues = z.infer<typeof createSchema>;

const editSchema = z.object({
  name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
  changelog: z.string().max(8192).optional().default(""),
  channel: z.enum(["stable", "beta", "internal"]),
  visible: z.boolean(),
  device_types_csv: z.string().default(""),
  publish: z.boolean(),
});

type EditValues = z.infer<typeof editSchema>;

function csvToArray(csv: string): string[] {
  return csv
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

export function CatalogPage() {
  const [search, setSearch] = useState("");
  const [channel, setChannel] = useState<CatalogChannel | "">("");
  const [visible, setVisible] = useState<"" | "true" | "false">("");
  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<CatalogEntry | null>(null);
  const [deployTarget, setDeployTarget] = useState<CatalogEntry | null>(null);

  const list = useListCatalog({
    q: search || undefined,
    channel: channel || undefined,
    visible: visible === "" ? undefined : visible === "true",
    page_size: 50,
  });

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Catalog</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Curated releases that end users can deploy. Drafts (no publish date) and the
            <code> internal</code> channel are admin-only.
          </p>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[16rem] flex-1">
              <Field label="Search" htmlFor="c-search">
                <Input
                  id="c-search"
                  placeholder="name or release name…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </Field>
            </div>
            <div className="w-44">
              <Field label="Channel" htmlFor="c-chan">
                <Select
                  id="c-chan"
                  value={channel}
                  onChange={(e) => setChannel(e.target.value as CatalogChannel | "")}
                >
                  <option value="">Any</option>
                  <option value="stable">stable</option>
                  <option value="beta">beta</option>
                  <option value="internal">internal</option>
                </Select>
              </Field>
            </div>
            <div className="w-44">
              <Field label="Visible" htmlFor="c-vis">
                <Select
                  id="c-vis"
                  value={visible}
                  onChange={(e) => setVisible(e.target.value as "" | "true" | "false")}
                >
                  <option value="">Any</option>
                  <option value="true">Visible</option>
                  <option value="false">Hidden</option>
                </Select>
              </Field>
            </div>
            <div>
              <Button onClick={() => setCreateOpen(true)}>Create entry</Button>
            </div>
          </div>
        </CardBody>
      </Card>

      <Card>
        <CardBody className="p-0">
          {list.isLoading ? (
            <div className="p-8 text-center text-sm text-slate-500">Loading…</div>
          ) : list.isError ? (
            <div className="p-8 text-center text-sm text-red-600">
              {(list.error as Error)?.message ?? "Failed to load catalog."}
            </div>
          ) : !list.data?.items.length ? (
            <div className="p-8 text-center text-sm text-slate-500">
              No catalog entries yet. Click <em>Create entry</em> to add one.
            </div>
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Name</Th>
                    <Th>Release</Th>
                    <Th>Channel</Th>
                    <Th>Visibility</Th>
                    <Th>Device types</Th>
                    <Th>Published</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((e) => (
                    <CatalogRow
                      key={e.id}
                      entry={e}
                      onEdit={() => setEditTarget(e)}
                      onDeploy={() => setDeployTarget(e)}
                    />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>

      <CreateDialog open={createOpen} onClose={() => setCreateOpen(false)} />
      <EditDialog entry={editTarget} onClose={() => setEditTarget(null)} />
      <DeployDialog
        open={deployTarget != null}
        entry={deployTarget}
        onClose={() => setDeployTarget(null)}
      />
    </div>
  );
}

function CatalogRow({
  entry,
  onEdit,
  onDeploy,
}: {
  entry: CatalogEntry;
  onEdit: () => void;
  onDeploy: () => void;
}) {
  const del = useDeleteCatalog();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onDelete() {
    if (!confirm(`Delete catalog entry "${entry.name}"?`)) return;
    setBusy(true);
    setError(null);
    try {
      await del.mutateAsync(entry.id);
    } catch (err) {
      setError((err as Error).message ?? "Could not delete.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <div className="text-sm">{entry.name}</div>
        {error ? <div className="text-xs text-red-600">{error}</div> : null}
      </Td>
      <Td>
        <code className="text-xs">{entry.mender_release_name}</code>
      </Td>
      <Td>
        <Pill tone={channelTone[entry.channel]}>{entry.channel}</Pill>
      </Td>
      <Td>
        <Pill tone={entry.visible ? "success" : "neutral"}>
          {entry.visible ? "visible" : "hidden"}
        </Pill>
      </Td>
      <Td>
        {entry.device_types.length ? (
          <span className="font-mono text-xs">{entry.device_types.join(", ")}</span>
        ) : (
          <span className="text-slate-400">—</span>
        )}
      </Td>
      <Td>
        {entry.published_at ? (
          <span className="font-mono text-xs">{formatTimestamp(entry.published_at)}</span>
        ) : (
          <Pill tone="warning">draft</Pill>
        )}
      </Td>
      <Td>
        <div className="flex items-center justify-end gap-2">
          <Button
            size="sm"
            variant="primary"
            onClick={onDeploy}
            disabled={busy || !entry.published_at}
            title={!entry.published_at ? "Publish first to deploy" : "Deploy this release"}
          >
            Deploy
          </Button>
          <Button size="sm" variant="secondary" onClick={onEdit} disabled={busy}>
            Edit
          </Button>
          <Button size="sm" variant="ghost" onClick={onDelete} disabled={busy}>
            Delete
          </Button>
        </div>
      </Td>
    </tr>
  );
}

function CreateDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const create = useCreateCatalog();
  const releases = useListMenderReleases({ page_size: 500 });
  const [serverError, setServerError] = useState<string | null>(null);
  const form = useForm<CreateValues>({
    resolver: zodResolver(createSchema),
    defaultValues: {
      name: "",
      mender_release_name: "",
      description: "",
      changelog: "",
      channel: "stable",
      visible: true,
      device_types_csv: "",
      publish: true,
    },
  });

  useEffect(() => {
    if (open) {
      form.reset();
      setServerError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  // When the user picks a release from the datalist, autofill
  // device_types_csv (if currently empty). This saves a copy-paste
  // step on the common path; manual edits are still allowed.
  function onReleaseChange(name: string) {
    form.setValue("mender_release_name", name);
    const match = releases.data?.items.find((r) => r.name === name);
    if (match && !form.getValues("device_types_csv")) {
      form.setValue("device_types_csv", match.device_types.join(", "));
    }
  }

  async function onSubmit(values: CreateValues) {
    setServerError(null);
    try {
      await create.mutateAsync({
        name: values.name,
        mender_release_name: values.mender_release_name,
        description: values.description,
        changelog: values.changelog,
        channel: values.channel,
        visible: values.visible,
        device_types: csvToArray(values.device_types_csv),
        publish: values.publish,
      });
      onClose();
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("A catalog entry already exists for that release name.");
          return;
        }
        setServerError(err.message || "Could not create entry.");
        return;
      }
      setServerError("Could not create entry. Network error?");
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="New catalog entry"
      description="Map a Mender Server release name to an end-user-visible entry."
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field label="Display name" htmlFor="cc-name" error={form.formState.errors.name?.message}>
          <Input id="cc-name" {...form.register("name")} />
        </Field>
        <Field
          label="Mender release"
          htmlFor="cc-rel"
          hint={
            releases.isLoading
              ? "Loading release list…"
              : releases.data?.items.length
                ? `Pick from the synced cache (${releases.data.items.length} releases). Hit "Sync now" on the Mender releases page if a recently-minted release is missing.`
                : "No releases in the cache yet. Open the Mender releases page and click \"Sync now\" first."
          }
          error={form.formState.errors.mender_release_name?.message}
        >
          <Input
            id="cc-rel"
            list="cc-rel-options"
            {...form.register("mender_release_name", {
              onChange: (e) => onReleaseChange(e.target.value),
            })}
            placeholder="widgetos-3.2.1"
          />
          <datalist id="cc-rel-options">
            {(releases.data?.items ?? []).map((r) => (
              <option key={r.name} value={r.name}>
                {r.device_types.length ? r.device_types.join(", ") : "(no device types)"}
              </option>
            ))}
          </datalist>
        </Field>
        <div className="grid gap-3 md:grid-cols-2">
          <Field label="Channel" htmlFor="cc-chan">
            <Select id="cc-chan" {...form.register("channel")}>
              <option value="stable">stable</option>
              <option value="beta">beta</option>
              <option value="internal">internal — admin only</option>
            </Select>
          </Field>
          <Field
            label="Device types"
            htmlFor="cc-dt"
            hint="Comma-separated. Must match Mender device_type strings."
          >
            <Input id="cc-dt" {...form.register("device_types_csv")} placeholder="raspberrypi4, nuc" />
          </Field>
        </div>
        <Field label="Description" htmlFor="cc-desc">
          <Textarea id="cc-desc" rows={3} {...form.register("description")} />
        </Field>
        <Field label="Changelog" htmlFor="cc-log">
          <Textarea id="cc-log" rows={3} {...form.register("changelog")} />
        </Field>
        <div className="flex items-center gap-4">
          <label className="flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
            <input type="checkbox" className="h-4 w-4" {...form.register("visible")} />
            Visible to end users
          </label>
          <label className="flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
            <input type="checkbox" className="h-4 w-4" {...form.register("publish")} />
            Publish now (otherwise saved as a draft)
          </label>
        </div>
        {serverError ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {serverError}
          </div>
        ) : null}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={create.isPending}>
            {create.isPending ? "Saving…" : "Create"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

function EditDialog({ entry, onClose }: { entry: CatalogEntry | null; onClose: () => void }) {
  const update = useUpdateCatalog();
  const [serverError, setServerError] = useState<string | null>(null);
  const form = useForm<EditValues>({
    resolver: zodResolver(editSchema),
    defaultValues: {
      name: "",
      description: "",
      changelog: "",
      channel: "stable",
      visible: true,
      device_types_csv: "",
      publish: false,
    },
  });

  useEffect(() => {
    if (entry) {
      form.reset({
        name: entry.name,
        description: entry.description,
        changelog: entry.changelog,
        channel: entry.channel,
        visible: entry.visible,
        device_types_csv: entry.device_types.join(", "),
        publish: entry.published_at != null,
      });
      setServerError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [entry?.id]);

  if (!entry) return null;

  async function onSubmit(values: EditValues) {
    if (!entry) return;
    setServerError(null);
    try {
      await update.mutateAsync({
        id: entry.id,
        body: {
          name: values.name,
          description: values.description,
          changelog: values.changelog,
          channel: values.channel,
          visible: values.visible,
          device_types: csvToArray(values.device_types_csv),
          publish: values.publish,
        },
      });
      onClose();
    } catch (err) {
      setServerError((err as Error).message ?? "Could not save.");
    }
  }

  return (
    <Dialog
      open={true}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="Edit catalog entry"
      description={`Mender release: ${entry.mender_release_name} (immutable)`}
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field label="Display name" htmlFor="ec-name" error={form.formState.errors.name?.message}>
          <Input id="ec-name" {...form.register("name")} />
        </Field>
        <div className="grid gap-3 md:grid-cols-2">
          <Field label="Channel" htmlFor="ec-chan">
            <Select id="ec-chan" {...form.register("channel")}>
              <option value="stable">stable</option>
              <option value="beta">beta</option>
              <option value="internal">internal — admin only</option>
            </Select>
          </Field>
          <Field label="Device types" htmlFor="ec-dt" hint="Comma-separated.">
            <Input id="ec-dt" {...form.register("device_types_csv")} />
          </Field>
        </div>
        <Field label="Description" htmlFor="ec-desc">
          <Textarea id="ec-desc" rows={3} {...form.register("description")} />
        </Field>
        <Field label="Changelog" htmlFor="ec-log">
          <Textarea id="ec-log" rows={3} {...form.register("changelog")} />
        </Field>
        <div className="flex items-center gap-4">
          <label className="flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
            <input type="checkbox" className="h-4 w-4" {...form.register("visible")} />
            Visible to end users
          </label>
          <label className="flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
            <input type="checkbox" className="h-4 w-4" {...form.register("publish")} />
            Published (uncheck to revert to draft)
          </label>
        </div>
        {serverError ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {serverError}
          </div>
        ) : null}
        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={update.isPending}>
            {update.isPending ? "Saving…" : "Save changes"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

function Th({ children }: { children: React.ReactNode }) {
  return (
    <th className="px-4 py-2 text-left text-xs font-medium uppercase tracking-wide text-slate-500">
      {children}
    </th>
  );
}

function Td({ children }: { children: React.ReactNode }) {
  return <td className="px-4 py-2 text-sm">{children}</td>;
}

import { useEffect, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  useCreateListing,
  useDeleteListing,
  useListListings,
  useUpdateListing,
} from "../lib/queries/channels";
import { useListMenderReleases } from "../lib/queries/menderReleases";
import { useListDeviceTypes } from "../lib/queries/devices";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { EntityThumb } from "../lib/ui/ImageUploader";
import { DownloadDialog } from "../lib/ui/DownloadDialog";
import { Dialog } from "../lib/ui/Dialog";
import { Field, Input, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Td, Th } from "../lib/ui/Table";
import { useDebouncedValue } from "../lib/ui/useDebouncedValue";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type { Listing } from "../lib/api/types";

const createSchema = z.object({
  name: z.string().min(1).max(256),
  mender_release_name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
  changelog: z.string().max(8192).optional().default(""),
  device_types_csv: z.string().default(""),
});

type CreateValues = z.infer<typeof createSchema>;

const editSchema = z.object({
  name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
  changelog: z.string().max(8192).optional().default(""),
  device_types_csv: z.string().default(""),
});

type EditValues = z.infer<typeof editSchema>;

function csvToArray(csv: string): string[] {
  return csv
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

// DeviceTypeChips renders a click-to-add suggestion strip below
// the comma-separated device_types input. The user's existing
// CSV is parsed; chips already in it are dimmed and disabled to
// keep idempotency obvious. Sources merge in priority order:
// Mender release's device_types (when one is picked) first, then
// in-fleet device_types from /api/v1/devices/device-types. Free-
// text in the input remains the canonical interface.
function DeviceTypeChips({
  csv,
  onAppend,
  fromRelease,
}: {
  csv: string;
  onAppend: (next: string) => void;
  fromRelease?: string[];
}) {
  const types = useListDeviceTypes();
  const inCSV = new Set(csvToArray(csv));
  const merged = new Set<string>();
  for (const t of fromRelease ?? []) merged.add(t);
  for (const t of types.data?.items ?? []) merged.add(t);
  const all = [...merged];
  if (all.length === 0) {
    if (types.isLoading) {
      return (
        <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
          Loading device-type suggestions…
        </p>
      );
    }
    return (
      <p className="mt-1 text-xs text-slate-500 dark:text-slate-400">
        No device-type suggestions yet — type the Mender device string by hand.
      </p>
    );
  }
  return (
    <div className="mt-1 flex flex-wrap gap-1">
      <span className="self-center text-xs text-slate-500 dark:text-slate-400">
        Suggestions:
      </span>
      {all.map((t) => {
        const used = inCSV.has(t);
        return (
          <button
            key={t}
            type="button"
            disabled={used}
            onClick={() => {
              const next = csv.trim() === "" ? t : csv.replace(/,\s*$/, "") + ", " + t;
              onAppend(next);
            }}
            className={
              "rounded-full border px-2 py-0.5 font-mono text-[0.7rem] " +
              (used
                ? "border-slate-200 bg-slate-50 text-slate-400 dark:border-slate-800 dark:bg-slate-900 dark:text-slate-600"
                : "border-slate-300 bg-white text-slate-700 hover:border-brand hover:text-brand dark:border-slate-700 dark:bg-slate-900 dark:text-slate-200")
            }
          >
            {t}
          </button>
        );
      })}
    </div>
  );
}

// ListingsPage manages the per-Mender-release rows the
// admin curates with display metadata. Channels (the named
// collections) are managed on /channels; this page is just the
// pool of listings they can pull from.
export function ListingsPage() {
  const [search, setSearch] = useState("");
  const debouncedSearch = useDebouncedValue(search);
  const [createOpen, setCreateOpen] = useState(false);
  const [editTarget, setEditTarget] = useState<Listing | null>(null);
  const [deployTarget, setDeployTarget] = useState<Listing | null>(null);
  const [downloadTarget, setDownloadTarget] = useState<Listing | null>(null);
  const [searchParams, setSearchParams] = useSearchParams();
  // Deep-link from /system/mender/releases: ?create=<release_name>
  // opens the dialog pre-filled with that Mender release. We strip
  // the param after consuming it so a refresh doesn't re-open the
  // dialog over an already-created listing.
  const prefillRelease = searchParams.get("create") ?? undefined;

  const list = useListListings({
    q: debouncedSearch || undefined,
    page_size: 50,
  });

  useEffect(() => {
    if (prefillRelease) {
      setCreateOpen(true);
    }
  }, [prefillRelease]);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Listings</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Per-release rows wrapping each Mender release with admin display metadata. Group
            them into channels on the <em>Channels</em> page; subscribe end users there.
          </p>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[16rem] flex-1">
              <Field label="Search" htmlFor="cr-search">
                <Input
                  id="cr-search"
                  placeholder="name or release name…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </Field>
            </div>
            <div>
              <Button onClick={() => setCreateOpen(true)}>Create listing</Button>
            </div>
          </div>
        </CardBody>
      </Card>

      <Card>
        <CardBody className="p-0">
          {list.isLoading ? (
            <StatePanel kind="loading" />
          ) : list.isError ? (
            <StatePanel kind="error" error={list.error} message="Failed to load listings." />
          ) : !list.data?.items.length ? (
            <StatePanel kind="empty" message="No listings yet. Click Create listing to wrap a Mender release." />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Name</Th>
                    <Th>Mender release</Th>
                    <Th>Device types</Th>
                    <Th>Updated</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((r) => (
                    <ReleaseRow
                      key={r.id}
                      release={r}
                      onEdit={() => setEditTarget(r)}
                      onDeploy={() => setDeployTarget(r)}
                      onDownload={() => setDownloadTarget(r)}
                    />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>

      <CreateDialog
        open={createOpen}
        prefillRelease={prefillRelease}
        onClose={() => {
          setCreateOpen(false);
          if (searchParams.has("create")) {
            const next = new URLSearchParams(searchParams);
            next.delete("create");
            setSearchParams(next, { replace: true });
          }
        }}
      />
      <EditDialog release={editTarget} onClose={() => setEditTarget(null)} />
      <DeployDialog
        open={deployTarget != null}
        release={deployTarget}
        onClose={() => setDeployTarget(null)}
      />
      <DownloadDialog
        open={downloadTarget != null}
        release={downloadTarget}
        scope="admin"
        onClose={() => setDownloadTarget(null)}
      />
    </div>
  );
}

function ReleaseRow({
  release,
  onEdit,
  onDeploy,
  onDownload,
}: {
  release: Listing;
  onEdit: () => void;
  onDeploy: () => void;
  onDownload: () => void;
}) {
  const del = useDeleteListing();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onDelete() {
    const ok = await confirm({
      title: "Delete listing?",
      body: (
        <>
          Delete the listing <code className="font-mono">{release.name}</code>?
          The wrapped Mender release stays untouched.
        </>
      ),
      confirmLabel: "Delete",
      tone: "danger",
    });
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      await del.mutateAsync(release.id);
    } catch (err) {
      setError((err as Error).message ?? "Could not delete.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr className="hover:bg-slate-50 dark:hover:bg-slate-900">
      <Td>
        <div className="flex items-center gap-2">
          <EntityThumb url={release.image_url} alt={release.name} />
          <Link
            to={`/listings/${release.id}`}
            className="text-sm text-slate-900 hover:underline dark:text-slate-100"
          >
            {release.name}
          </Link>
        </div>
        {error ? <div className="text-xs text-red-600">{error}</div> : null}
      </Td>
      <Td>
        <code className="text-xs">{release.mender_release_name}</code>
      </Td>
      <Td>
        {release.device_types.length ? (
          <span className="font-mono text-xs">{release.device_types.join(", ")}</span>
        ) : (
          <span className="text-slate-400">—</span>
        )}
      </Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(release.updated_at)}</span>
      </Td>
      <Td>
        <div className="flex items-center justify-end gap-2">
          <Button size="sm" variant="primary" onClick={onDeploy} disabled={busy}>
            Deploy
          </Button>
          <Button size="sm" variant="secondary" onClick={onDownload} disabled={busy}>
            Download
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

function CreateDialog({
  open,
  onClose,
  prefillRelease,
}: {
  open: boolean;
  onClose: () => void;
  prefillRelease?: string;
}) {
  const create = useCreateListing();
  const releases = useListMenderReleases({ page_size: 500 });
  const [serverError, setServerError] = useState<string | null>(null);
  const form = useForm<CreateValues>({
    resolver: zodResolver(createSchema),
    defaultValues: {
      name: "",
      mender_release_name: "",
      description: "",
      changelog: "",
      device_types_csv: "",
    },
  });

  useEffect(() => {
    if (open) {
      form.reset();
      setServerError(null);
      // Pre-fill mender_release_name + the matching device_types
      // from the cached release if a deep-link asked for it. The
      // display name defaults to the release name; the admin can
      // edit it before submitting.
      if (prefillRelease) {
        form.setValue("mender_release_name", prefillRelease);
        form.setValue("name", prefillRelease);
        const match = releases.data?.items.find((r) => r.name === prefillRelease);
        if (match) {
          form.setValue("device_types_csv", match.device_types.join(", "));
        }
      }
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, prefillRelease, releases.data?.items]);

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
        device_types: csvToArray(values.device_types_csv),
      });
      onClose();
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("A listing already exists for that Mender release name.");
          return;
        }
        setServerError(err.message || "Could not create listing.");
        return;
      }
      setServerError("Could not create listing. Network error?");
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="New listing"
      description="Wrap a Mender Server release with admin display metadata."
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field label="Display name" htmlFor="cr-name" error={form.formState.errors.name?.message}>
          <Input id="cr-name" {...form.register("name")} />
        </Field>
        <Field
          label="Mender release"
          htmlFor="cr-rel"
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
            id="cr-rel"
            list="cr-rel-options"
            {...form.register("mender_release_name", {
              onChange: (e) => onReleaseChange(e.target.value),
            })}
            placeholder="widgetos-3.2.1"
          />
          <datalist id="cr-rel-options">
            {(releases.data?.items ?? []).map((r) => (
              <option key={r.name} value={r.name}>
                {r.device_types.length ? r.device_types.join(", ") : "(no device types)"}
              </option>
            ))}
          </datalist>
        </Field>
        <Field
          label="Device types"
          htmlFor="cr-dt"
          hint="Comma-separated. Must match Mender device_type strings."
        >
          <Input id="cr-dt" {...form.register("device_types_csv")} placeholder="raspberrypi4, nuc" />
          <DeviceTypeChips
            csv={form.watch("device_types_csv") ?? ""}
            onAppend={(next) => form.setValue("device_types_csv", next, { shouldDirty: true })}
            fromRelease={
              releases.data?.items.find(
                (r) => r.name === form.watch("mender_release_name"),
              )?.device_types
            }
          />
        </Field>
        <Field label="Description" htmlFor="cr-desc">
          <Textarea id="cr-desc" rows={3} {...form.register("description")} />
        </Field>
        <Field label="Changelog" htmlFor="cr-log">
          <Textarea id="cr-log" rows={3} {...form.register("changelog")} />
        </Field>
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

function EditDialog({ release, onClose }: { release: Listing | null; onClose: () => void }) {
  const update = useUpdateListing();
  const [serverError, setServerError] = useState<string | null>(null);
  const form = useForm<EditValues>({
    resolver: zodResolver(editSchema),
    defaultValues: {
      name: "",
      description: "",
      changelog: "",
      device_types_csv: "",
    },
  });

  useEffect(() => {
    if (release) {
      form.reset({
        name: release.name,
        description: release.description,
        changelog: release.changelog,
        device_types_csv: release.device_types.join(", "),
      });
      setServerError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [release?.id]);

  if (!release) return null;

  async function onSubmit(values: EditValues) {
    if (!release) return;
    setServerError(null);
    try {
      await update.mutateAsync({
        id: release.id,
        body: {
          name: values.name,
          description: values.description,
          changelog: values.changelog,
          device_types: csvToArray(values.device_types_csv),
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
      title="Edit listing"
      description={`Mender release: ${release.mender_release_name} (immutable)`}
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field label="Display name" htmlFor="er-name" error={form.formState.errors.name?.message}>
          <Input id="er-name" {...form.register("name")} />
        </Field>
        <Field label="Device types" htmlFor="er-dt" hint="Comma-separated.">
          <Input id="er-dt" {...form.register("device_types_csv")} />
          <DeviceTypeChips
            csv={form.watch("device_types_csv") ?? ""}
            onAppend={(next) => form.setValue("device_types_csv", next, { shouldDirty: true })}
            fromRelease={release.device_types}
          />
        </Field>
        <Field label="Description" htmlFor="er-desc">
          <Textarea id="er-desc" rows={3} {...form.register("description")} />
        </Field>
        <Field label="Changelog" htmlFor="er-log">
          <Textarea id="er-log" rows={3} {...form.register("changelog")} />
        </Field>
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

import { useEffect, useState } from "react";
import { Link, useNavigate } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import {
  useCreateChannel,
  useDeleteChannel,
  useListChannels,
} from "../lib/queries/channels";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { Dialog } from "../lib/ui/Dialog";
import { EntityThumb } from "../lib/ui/ImageUploader";
import { Field, Input, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";
import type { Channel } from "../lib/api/types";

const createSchema = z.object({
  name: z.string().min(1).max(256),
  description: z.string().max(8192).optional().default(""),
  visible: z.boolean().default(true),
});

type CreateValues = z.infer<typeof createSchema>;

// ChannelsPage lists every named channel and lets the admin
// create / delete top-level entries. Members and subscribers are
// managed on the per-channel detail page.
export function ChannelsPage() {
  const list = useListChannels();
  const [createOpen, setCreateOpen] = useState(false);

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <div>
              <CardTitle>Channels</CardTitle>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Named admin-curated collections of releases. End users see only channels
                they're subscribed to; flipping a channel hidden disables every member at
                once without a delete.
              </p>
            </div>
            <Button onClick={() => setCreateOpen(true)}>Create channel</Button>
          </div>
        </CardHeader>
        <CardBody className="p-0">
          {list.isLoading ? (
            <StatePanel kind="loading" />
          ) : list.isError ? (
            <StatePanel kind="error" error={list.error} message="Failed to load channels." />
          ) : !list.data?.items.length ? (
            <StatePanel kind="empty" message="No channels yet. Click Create channel to add one." />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Name</Th>
                    <Th>Description</Th>
                    <Th>Status</Th>
                    <Th>Updated</Th>
                    <Th>{" "}</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((c) => (
                    <ChannelRow key={c.id} cat={c} />
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>

      <CreateDialog open={createOpen} onClose={() => setCreateOpen(false)} />
    </div>
  );
}

function ChannelRow({ cat }: { cat: Channel }) {
  const del = useDeleteChannel();
  const navigate = useNavigate();
  const confirm = useConfirm();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onDelete() {
    const ok = await confirm({
      title: "Delete channel?",
      body: (
        <>
          Delete the channel <code className="font-mono">{cat.name}</code>?
          Listing memberships and subscriber rows will be cascaded; the
          listings themselves remain.
        </>
      ),
      confirmLabel: "Delete",
      tone: "danger",
    });
    if (!ok) return;
    setBusy(true);
    setError(null);
    try {
      await del.mutateAsync(cat.id);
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
          <EntityThumb url={cat.image_url} alt={cat.name} />
          <Link
            to={`/channels/${cat.id}`}
            className="text-sm font-medium text-slate-700 hover:underline dark:text-slate-200"
          >
            {cat.name}
          </Link>
        </div>
        {error ? <div className="text-xs text-red-600">{error}</div> : null}
      </Td>
      <Td>
        <span className="text-xs text-slate-500 dark:text-slate-400">
          {cat.description || "—"}
        </span>
      </Td>
      <Td>
        <Pill tone={cat.visible ? "success" : "neutral"}>
          {cat.visible ? "visible" : "hidden"}
        </Pill>
      </Td>
      <Td>
        <span className="font-mono text-xs">{formatTimestamp(cat.updated_at)}</span>
      </Td>
      <Td>
        <div className="flex items-center justify-end gap-2">
          <Button
            size="sm"
            variant="secondary"
            onClick={() => navigate(`/channels/${cat.id}`)}
            disabled={busy}
          >
            Manage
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
  const create = useCreateChannel();
  const [serverError, setServerError] = useState<string | null>(null);
  const form = useForm<CreateValues>({
    resolver: zodResolver(createSchema),
    defaultValues: { name: "", description: "", visible: true },
  });

  useEffect(() => {
    if (open) {
      form.reset();
      setServerError(null);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  async function onSubmit(values: CreateValues) {
    setServerError(null);
    try {
      await create.mutateAsync({
        name: values.name,
        description: values.description,
        visible: values.visible,
      });
      onClose();
    } catch (err) {
      if (err instanceof ApiError) {
        if (err.status === 409) {
          setServerError("A channel already exists with that name.");
          return;
        }
        setServerError(err.message || "Could not create channel.");
        return;
      }
      setServerError("Could not create channel. Network error?");
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title="New channel"
      description="A named collection of releases. Add members and subscribe end users from the detail page after creating."
    >
      <form className="flex flex-col gap-3" onSubmit={form.handleSubmit(onSubmit)} noValidate>
        <Field label="Name" htmlFor="cc-name" error={form.formState.errors.name?.message}>
          <Input id="cc-name" {...form.register("name")} />
        </Field>
        <Field label="Description" htmlFor="cc-desc">
          <Textarea id="cc-desc" rows={3} {...form.register("description")} />
        </Field>
        <label className="flex items-center gap-2 text-sm text-slate-700 dark:text-slate-300">
          <input type="checkbox" className="h-4 w-4" {...form.register("visible")} />
          Visible to end users (uncheck to keep the channel disabled until ready)
        </label>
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

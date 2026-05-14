import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  channelKeys,
  useAttachListing,
  useAddChannelOrgSubscriber,
  useAddChannelSubscriber,
  useGetChannel,
  useDetachListing,
  useRemoveChannelOrgSubscriber,
  useRemoveChannelSubscriber,
  useUpdateChannel,
} from "../lib/queries/channels";
import { useListListings } from "../lib/queries/channels";
import { useListOrganizations } from "../lib/queries/organizations";
import { useListUsers } from "../lib/queries/users";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { ImageUploader } from "../lib/ui/ImageUploader";
import { Field, Input, Select, Textarea } from "../lib/ui/Input";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { ApiError } from "../lib/api/client";
import { DownloadDialog } from "../lib/ui/DownloadDialog";
import type { Listing } from "../lib/api/types";

// ChannelDetailPage shows one channel's listings and subscribers,
// with controls to add or remove either. It's the daily-driver page
// for "I want to put a listing on this customer's channel" or
// "subscribe Alice to the Industrial channel".
export function ChannelDetailPage() {
  const qc = useQueryClient();
  const { id } = useParams<{ id: string }>();
  const detail = useGetChannel(id);
  const update = useUpdateChannel();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [visible, setVisible] = useState(true);
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (detail.data) {
      setName(detail.data.channel.name);
      setDescription(detail.data.channel.description);
      setVisible(detail.data.channel.visible);
    }
  }, [detail.data?.channel.id]); // eslint-disable-line react-hooks/exhaustive-deps

  if (detail.isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (detail.isError || !detail.data) {
    return <StatePanel kind="error" error={detail.error} message="Failed to load channel." />;
  }

  const c = detail.data.channel;

  async function onSaveMeta() {
    if (!c.id) return;
    setSaveError(null);
    try {
      await update.mutateAsync({
        id: c.id,
        body: { name, description, visible },
      });
    } catch (err) {
      if (err instanceof ApiError) {
        setSaveError(err.message || "Could not save.");
        return;
      }
      setSaveError("Could not save. Network error?");
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="text-xs">
        <Link to="/channels" className="text-slate-500 hover:underline dark:text-slate-400">
          ← All channels
        </Link>
      </div>

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <CardTitle>{c.name}</CardTitle>
            <Pill tone={visible ? "success" : "neutral"}>
              {visible ? "visible" : "hidden"}
            </Pill>
          </div>
        </CardHeader>
        <CardBody>
          <div className="grid gap-3 md:grid-cols-2">
            <Field label="Name" htmlFor="cd-name">
              <Input id="cd-name" value={name} onChange={(e) => setName(e.target.value)} />
            </Field>
            <Field label="Visible" htmlFor="cd-visible">
              <Select
                id="cd-visible"
                value={visible ? "true" : "false"}
                onChange={(e) => setVisible(e.target.value === "true")}
              >
                <option value="true">visible to subscribers</option>
                <option value="false">hidden (kill switch)</option>
              </Select>
            </Field>
          </div>
          <div className="mt-3">
            <ImageUploader
              label="Image"
              endpoint={`/api/v1/channels/${c.id}/image`}
              currentUrl={c.image_url}
              maxEdgeHint={512}
              onChange={() => {
                void qc.invalidateQueries({ queryKey: channelKeys.all });
              }}
            />
          </div>
          <Field label="Description" htmlFor="cd-desc">
            <Textarea
              id="cd-desc"
              rows={3}
              value={description}
              onChange={(e) => setDescription(e.target.value)}
            />
          </Field>
          {saveError ? (
            <div className="mt-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {saveError}
            </div>
          ) : null}
          <div className="mt-3 flex justify-end">
            <Button onClick={() => void onSaveMeta()} disabled={update.isPending}>
              {update.isPending ? "Saving…" : "Save metadata"}
            </Button>
          </div>
        </CardBody>
      </Card>

      <ListingsCard channelID={c.id} listingIDs={detail.data.listings.map((m) => m.id)} />
      <SubscribersCard
        channelID={c.id}
        subscriberIDs={detail.data.subscribers.map((s) => s.user_id)}
      />
      <OrgSubscribersCard
        channelID={c.id}
        orgIDs={detail.data.org_subscribers.map((s) => s.organization_id)}
      />
    </div>
  );
}

function ListingsCard({ channelID, listingIDs }: { channelID: string; listingIDs: string[] }) {
  const detail = useGetChannel(channelID);
  const releases = useListListings({ page_size: 200 });
  const add = useAttachListing();
  const remove = useDetachListing();
  const confirm = useConfirm();
  const [pickerOpen, setPickerOpen] = useState(false);
  const [selected, setSelected] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [downloadTarget, setDownloadTarget] = useState<Listing | null>(null);

  const candidates = useMemo(() => {
    const have = new Set(listingIDs);
    return (releases.data?.items ?? []).filter((r) => !have.has(r.id));
  }, [listingIDs, releases.data?.items]);

  async function onAdd() {
    if (!selected) return;
    setError(null);
    try {
      await add.mutateAsync({ channelID, listingID: selected });
      setSelected("");
      setPickerOpen(false);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not attach listing.");
        return;
      }
      setError("Could not attach listing.");
    }
  }

  async function onRemove(listingID: string) {
    const ok = await confirm({
      title: "Detach listing?",
      body: "Subscribers lose access to this listing through this channel. The listing itself is unaffected.",
      confirmLabel: "Detach",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await remove.mutateAsync({ channelID, listingID });
    } catch (err) {
      setError((err as Error).message ?? "Could not remove.");
    }
  }

  const allListings = useMemo(() => detail.data?.listings ?? [], [detail.data?.listings]);
  const [search, setSearch] = useState("");
  const listings = useMemo(() => {
    if (!search) return allListings;
    const needle = search.toLowerCase();
    return allListings.filter(
      (l) =>
        l.name.toLowerCase().includes(needle) ||
        l.mender_release_name.toLowerCase().includes(needle),
    );
  }, [allListings, search]);

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Listings</CardTitle>
          {!pickerOpen ? (
            <Button size="sm" onClick={() => setPickerOpen(true)} disabled={!candidates.length}>
              {candidates.length ? "Add listing" : "All listings attached"}
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardBody>
        {allListings.length > 5 ? (
          <div className="mb-3">
            <Field label="Filter" htmlFor="cd-listings-q">
              <Input
                id="cd-listings-q"
                placeholder="name or mender release…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </Field>
          </div>
        ) : null}
        {pickerOpen ? (
          <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border border-slate-200 p-3 dark:border-slate-800">
            <div className="flex-1">
              <Field label="Listing" htmlFor="cd-add-rel">
                <Select
                  id="cd-add-rel"
                  value={selected}
                  onChange={(e) => setSelected(e.target.value)}
                >
                  <option value="">Select a listing…</option>
                  {candidates.map((r) => (
                    <option key={r.id} value={r.id}>
                      {r.name} ({r.mender_release_name})
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Button onClick={() => void onAdd()} disabled={!selected || add.isPending}>
              {add.isPending ? "Adding…" : "Add"}
            </Button>
            <Button
              variant="secondary"
              onClick={() => {
                setPickerOpen(false);
                setSelected("");
                setError(null);
              }}
            >
              Cancel
            </Button>
          </div>
        ) : null}
        {error ? (
          <div className="mb-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        {!listings.length ? (
          <div className="text-sm text-slate-500 dark:text-slate-400">
            No listings in this channel yet. Click <em>Add listing</em> above to attach one.
          </div>
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {listings.map((m) => (
              <li key={m.id} className="flex items-center justify-between py-2">
                <div>
                  <Link
                    to={`/listings/${m.id}`}
                    className="text-sm font-medium text-slate-900 hover:underline dark:text-slate-100"
                  >
                    {m.name}
                  </Link>
                  <div className="text-xs text-slate-500 dark:text-slate-400">
                    <code className="font-mono">{m.mender_release_name}</code>
                    {m.device_types.length ? (
                      <span> · {m.device_types.join(", ")}</span>
                    ) : null}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <Button size="sm" variant="secondary" onClick={() => setDownloadTarget(m)}>
                    Download
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => void onRemove(m.id)}>
                    Remove
                  </Button>
                </div>
              </li>
            ))}
          </ul>
        )}
      </CardBody>
      <DownloadDialog
        open={downloadTarget != null}
        release={downloadTarget}
        scope="admin"
        onClose={() => setDownloadTarget(null)}
      />
    </Card>
  );
}

function SubscribersCard({
  channelID,
  subscriberIDs,
}: {
  channelID: string;
  subscriberIDs: string[];
}) {
  const detail = useGetChannel(channelID);
  const users = useListUsers({ page_size: 200 });
  const add = useAddChannelSubscriber();
  const remove = useRemoveChannelSubscriber();
  const confirm = useConfirm();
  const [pickerOpen, setPickerOpen] = useState(false);
  const [selected, setSelected] = useState("");
  const [error, setError] = useState<string | null>(null);

  const candidates = useMemo(() => {
    const have = new Set(subscriberIDs);
    return (users.data?.items ?? []).filter((u) => !have.has(u.id));
  }, [subscriberIDs, users.data?.items]);

  async function onAdd() {
    if (!selected) return;
    setError(null);
    try {
      await add.mutateAsync({ channelID, userID: selected });
      setSelected("");
      setPickerOpen(false);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not subscribe.");
        return;
      }
      setError("Could not subscribe.");
    }
  }

  async function onRemove(userID: string) {
    const ok = await confirm({
      title: "Remove subscriber?",
      body: "The user loses access to listings they reach through this channel only. Other channels are unaffected.",
      confirmLabel: "Remove",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await remove.mutateAsync({ channelID, userID });
    } catch (err) {
      setError((err as Error).message ?? "Could not remove.");
    }
  }

  const allSubs = useMemo(() => detail.data?.subscribers ?? [], [detail.data?.subscribers]);
  const [search, setSearch] = useState("");
  const subs = useMemo(() => {
    if (!search) return allSubs;
    const needle = search.toLowerCase();
    return allSubs.filter(
      (s) =>
        s.email.toLowerCase().includes(needle) ||
        s.display_name.toLowerCase().includes(needle),
    );
  }, [allSubs, search]);

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Subscribers</CardTitle>
          {!pickerOpen ? (
            <Button size="sm" onClick={() => setPickerOpen(true)} disabled={!candidates.length}>
              {candidates.length ? "Subscribe user" : "All users subscribed"}
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardBody>
        {allSubs.length > 5 ? (
          <div className="mb-3">
            <Field label="Filter" htmlFor="cd-subs-q">
              <Input
                id="cd-subs-q"
                placeholder="email or display name…"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
            </Field>
          </div>
        ) : null}
        {pickerOpen ? (
          <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border border-slate-200 p-3 dark:border-slate-800">
            <div className="flex-1">
              <Field label="User" htmlFor="cd-add-user">
                <Select
                  id="cd-add-user"
                  value={selected}
                  onChange={(e) => setSelected(e.target.value)}
                >
                  <option value="">Select a user…</option>
                  {candidates.map((u) => (
                    <option key={u.id} value={u.id}>
                      {u.email} — {u.display_name} ({u.role})
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Button onClick={() => void onAdd()} disabled={!selected || add.isPending}>
              {add.isPending ? "Subscribing…" : "Subscribe"}
            </Button>
            <Button
              variant="secondary"
              onClick={() => {
                setPickerOpen(false);
                setSelected("");
                setError(null);
              }}
            >
              Cancel
            </Button>
          </div>
        ) : null}
        {error ? (
          <div className="mb-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        {!subs.length ? (
          <div className="text-sm text-slate-500 dark:text-slate-400">
            No subscribers yet. Click <em>Subscribe user</em> above to add one.
          </div>
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {subs.map((s) => (
              <li key={s.user_id} className="flex items-center justify-between py-2">
                <div>
                  <div className="text-sm font-medium">{s.email}</div>
                  <div className="text-xs text-slate-500 dark:text-slate-400">
                    {s.display_name} ({s.role})
                  </div>
                </div>
                <Button size="sm" variant="ghost" onClick={() => void onRemove(s.user_id)}>
                  Remove
                </Button>
              </li>
            ))}
          </ul>
        )}
      </CardBody>
    </Card>
  );
}

// OrgSubscribersCard mirrors SubscribersCard at the organization
// axis. Adding an org here gives every member of that org
// visibility on the channel — handy for "everyone in the Acme
// team gets the Beta channel" without per-user clicks.
function OrgSubscribersCard({
  channelID,
  orgIDs,
}: {
  channelID: string;
  orgIDs: string[];
}) {
  const detail = useGetChannel(channelID);
  const orgs = useListOrganizations();
  const add = useAddChannelOrgSubscriber();
  const remove = useRemoveChannelOrgSubscriber();
  const confirm = useConfirm();
  const [pickerOpen, setPickerOpen] = useState(false);
  const [selected, setSelected] = useState("");
  const [error, setError] = useState<string | null>(null);

  const candidates = useMemo(() => {
    const have = new Set(orgIDs);
    return (orgs.data?.items ?? []).filter((o) => !have.has(o.id));
  }, [orgIDs, orgs.data?.items]);

  async function onAdd() {
    if (!selected) return;
    setError(null);
    try {
      await add.mutateAsync({ channelID, orgID: selected });
      setSelected("");
      setPickerOpen(false);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not subscribe organization.");
        return;
      }
      setError("Could not subscribe organization.");
    }
  }

  async function onRemove(orgID: string) {
    const ok = await confirm({
      title: "Remove organization subscription?",
      body: "Members of this organization lose access to listings they reach through this channel only.",
      confirmLabel: "Remove",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await remove.mutateAsync({ channelID, orgID });
    } catch (err) {
      setError((err as Error).message ?? "Could not remove.");
    }
  }

  const subs = detail.data?.org_subscribers ?? [];

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Organizations</CardTitle>
          {!pickerOpen ? (
            <Button size="sm" onClick={() => setPickerOpen(true)} disabled={!candidates.length}>
              {candidates.length ? "Subscribe organization" : "All orgs subscribed"}
            </Button>
          ) : null}
        </div>
        <p className="text-xs text-slate-500 dark:text-slate-400">
          Every member of a subscribed organization sees this channel.
        </p>
      </CardHeader>
      <CardBody>
        {pickerOpen ? (
          <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border border-slate-200 p-3 dark:border-slate-800">
            <div className="flex-1">
              <Field label="Organization" htmlFor="cd-add-org">
                <Select id="cd-add-org" value={selected} onChange={(e) => setSelected(e.target.value)}>
                  <option value="">Select an organization…</option>
                  {candidates.map((o) => (
                    <option key={o.id} value={o.id}>
                      {o.name}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <Button onClick={() => void onAdd()} disabled={!selected || add.isPending}>
              {add.isPending ? "Subscribing…" : "Subscribe"}
            </Button>
            <Button
              variant="secondary"
              onClick={() => {
                setPickerOpen(false);
                setSelected("");
                setError(null);
              }}
            >
              Cancel
            </Button>
          </div>
        ) : null}
        {error ? (
          <div className="mb-2 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}
        {!subs.length ? (
          <div className="text-sm text-slate-500 dark:text-slate-400">
            No organizations subscribed yet. Click <em>Subscribe organization</em> above to add one.
          </div>
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {subs.map((s) => (
              <li key={s.organization_id} className="flex items-center justify-between py-2">
                <div>
                  <div className="text-sm font-medium">{s.name}</div>
                  {s.description ? (
                    <div className="text-xs text-slate-500 dark:text-slate-400">{s.description}</div>
                  ) : null}
                </div>
                <Button size="sm" variant="ghost" onClick={() => void onRemove(s.organization_id)}>
                  Remove
                </Button>
              </li>
            ))}
          </ul>
        )}
      </CardBody>
    </Card>
  );
}

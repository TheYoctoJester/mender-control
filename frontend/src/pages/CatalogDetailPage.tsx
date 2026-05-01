import { useEffect, useMemo, useState } from "react";
import { Link, useParams } from "react-router-dom";
import {
  useAddCatalogMember,
  useAddCatalogSubscriber,
  useGetCatalog,
  useRemoveCatalogMember,
  useRemoveCatalogSubscriber,
  useUpdateCatalog,
} from "../lib/queries/catalog";
import { useListCatalogReleases } from "../lib/queries/catalog";
import { useListUsers } from "../lib/queries/users";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input, Select } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import { ApiError } from "../lib/api/client";

// CatalogDetailPage shows one catalog's members and subscribers,
// with controls to add or remove either. It's the daily-driver page
// for "I want to put a release into this customer's catalog" or
// "subscribe Alice to the Industrial catalog".
export function CatalogDetailPage() {
  const { id } = useParams<{ id: string }>();
  const detail = useGetCatalog(id);
  const update = useUpdateCatalog();
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [visible, setVisible] = useState(true);
  const [saveError, setSaveError] = useState<string | null>(null);

  useEffect(() => {
    if (detail.data) {
      setName(detail.data.catalog.name);
      setDescription(detail.data.catalog.description);
      setVisible(detail.data.catalog.visible);
    }
  }, [detail.data?.catalog.id]); // eslint-disable-line react-hooks/exhaustive-deps

  if (detail.isLoading) {
    return <div className="p-8 text-center text-sm text-slate-500">Loading…</div>;
  }
  if (detail.isError || !detail.data) {
    return (
      <div className="p-8 text-center text-sm text-red-600">
        {(detail.error as Error)?.message ?? "Failed to load catalog."}
      </div>
    );
  }

  const c = detail.data.catalog;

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
        <Link to="/catalogs" className="text-slate-500 hover:underline dark:text-slate-400">
          ← All catalogs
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
          <Field label="Description" htmlFor="cd-desc">
            <Input
              id="cd-desc"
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

      <MembersCard catalogID={c.id} memberIDs={detail.data.members.map((m) => m.id)} />
      <SubscribersCard
        catalogID={c.id}
        subscriberIDs={detail.data.subscribers.map((s) => s.user_id)}
      />
    </div>
  );
}

function MembersCard({ catalogID, memberIDs }: { catalogID: string; memberIDs: string[] }) {
  const detail = useGetCatalog(catalogID);
  const releases = useListCatalogReleases({ page_size: 200 });
  const add = useAddCatalogMember();
  const remove = useRemoveCatalogMember();
  const [pickerOpen, setPickerOpen] = useState(false);
  const [selected, setSelected] = useState("");
  const [error, setError] = useState<string | null>(null);

  const candidates = useMemo(() => {
    const have = new Set(memberIDs);
    return (releases.data?.items ?? []).filter((r) => !have.has(r.id));
  }, [memberIDs, releases.data?.items]);

  async function onAdd() {
    if (!selected) return;
    setError(null);
    try {
      await add.mutateAsync({ catalogID, releaseID: selected });
      setSelected("");
      setPickerOpen(false);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not add member.");
        return;
      }
      setError("Could not add member.");
    }
  }

  async function onRemove(releaseID: string) {
    if (!confirm("Remove this release from the catalog?")) return;
    setError(null);
    try {
      await remove.mutateAsync({ catalogID, releaseID });
    } catch (err) {
      setError((err as Error).message ?? "Could not remove.");
    }
  }

  const members = detail.data?.members ?? [];

  return (
    <Card>
      <CardHeader>
        <div className="flex flex-wrap items-baseline justify-between gap-3">
          <CardTitle>Member releases</CardTitle>
          {!pickerOpen ? (
            <Button size="sm" onClick={() => setPickerOpen(true)} disabled={!candidates.length}>
              {candidates.length ? "Add release" : "All releases already in"}
            </Button>
          ) : null}
        </div>
      </CardHeader>
      <CardBody>
        {pickerOpen ? (
          <div className="mb-3 flex flex-wrap items-end gap-2 rounded-md border border-slate-200 p-3 dark:border-slate-800">
            <div className="flex-1">
              <Field label="Release" htmlFor="cd-add-rel">
                <Select
                  id="cd-add-rel"
                  value={selected}
                  onChange={(e) => setSelected(e.target.value)}
                >
                  <option value="">Select a release…</option>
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
        {!members.length ? (
          <div className="text-sm text-slate-500 dark:text-slate-400">
            No releases in this catalog yet. Click <em>Add release</em> above to attach one.
          </div>
        ) : (
          <ul className="divide-y divide-slate-100 dark:divide-slate-800">
            {members.map((m) => (
              <li key={m.id} className="flex items-center justify-between py-2">
                <div>
                  <div className="text-sm font-medium">{m.name}</div>
                  <div className="text-xs text-slate-500 dark:text-slate-400">
                    <code className="font-mono">{m.mender_release_name}</code>
                    {m.device_types.length ? (
                      <span> · {m.device_types.join(", ")}</span>
                    ) : null}
                  </div>
                </div>
                <Button size="sm" variant="ghost" onClick={() => void onRemove(m.id)}>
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

function SubscribersCard({
  catalogID,
  subscriberIDs,
}: {
  catalogID: string;
  subscriberIDs: string[];
}) {
  const detail = useGetCatalog(catalogID);
  const users = useListUsers({ page_size: 200 });
  const add = useAddCatalogSubscriber();
  const remove = useRemoveCatalogSubscriber();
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
      await add.mutateAsync({ catalogID, userID: selected });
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
    if (!confirm("Remove this user's subscription?")) return;
    setError(null);
    try {
      await remove.mutateAsync({ catalogID, userID });
    } catch (err) {
      setError((err as Error).message ?? "Could not remove.");
    }
  }

  const subs = detail.data?.subscribers ?? [];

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

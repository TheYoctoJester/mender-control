import { useMemo, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  useListMenderReleases,
  useTriggerMenderReleaseSync,
} from "../lib/queries/menderReleases";
import { useListListings } from "../lib/queries/channels";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { Field, Input } from "../lib/ui/Input";
import { Pill } from "../lib/ui/Status";
import { StatePanel } from "../lib/ui/StatePanel";
import { useDebouncedValue } from "../lib/ui/useDebouncedValue";
import { Td, Th } from "../lib/ui/Table";
import { ApiError } from "../lib/api/client";
import { formatTimestamp } from "../lib/format";

// MenderReleasesPage browses the worker-owned mender_releases cache.
// It's the source the listing Create picker pulls from, so this page
// doubles as a "what's the cache currently aware of" debug surface.
// "Sync now" enqueues a one-off worker job; the page polls every 3s
// for ~30s after submission so the freshly-synced rows show up.
export function MenderReleasesPage() {
  const [search, setSearch] = useState("");
  const debouncedSearch = useDebouncedValue(search);
  const [polling, setPolling] = useState(false);
  const [syncError, setSyncError] = useState<string | null>(null);
  const navigate = useNavigate();

  const list = useListMenderReleases({
    q: debouncedSearch || undefined,
    page_size: 200,
  });
  const sync = useTriggerMenderReleaseSync();
  // Cross-reference existing listings so we can dim the row's
  // action when a listing already wraps the release; clicking
  // Create on a row already in the catalog would just 409.
  const listings = useListListings({ page_size: 500 });
  const wrapped = useMemo(() => {
    const set = new Set<string>();
    for (const l of listings.data?.items ?? []) {
      set.add(l.mender_release_name);
    }
    return set;
  }, [listings.data?.items]);

  async function onSync() {
    setSyncError(null);
    try {
      await sync.mutateAsync();
      setPolling(true);
      // Stop polling after ~30s — the worker is fast on a small
      // tenant, and even a slow run will land within a couple of
      // poll-base-interval ticks.
      const start = Date.now();
      const tick = window.setInterval(() => {
        void list.refetch();
        if (Date.now() - start > 30_000) {
          window.clearInterval(tick);
          setPolling(false);
        }
      }, 3000);
    } catch (err) {
      if (err instanceof ApiError) {
        setSyncError(err.message || "Could not enqueue sync.");
        return;
      }
      setSyncError("Could not enqueue sync. Network error?");
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <Card>
        <CardHeader>
          <CardTitle>Mender releases</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            Local cache of releases discovered on Mender Server. The listing{" "}
            <em>Create</em> picker reads from this list.
          </p>
        </CardHeader>
        <CardBody>
          <div className="flex flex-wrap items-end gap-3">
            <div className="min-w-[16rem] flex-1">
              <Field label="Search" htmlFor="mr-search">
                <Input
                  id="mr-search"
                  placeholder="release name…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </Field>
            </div>
            <div>
              <Button onClick={() => void onSync()} disabled={sync.isPending || polling}>
                {polling ? "Syncing…" : sync.isPending ? "Enqueuing…" : "Sync now"}
              </Button>
            </div>
          </div>
          {syncError ? (
            <div className="mt-3 rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {syncError}
            </div>
          ) : null}
        </CardBody>
      </Card>

      <Card>
        <CardBody className="p-0">
          {list.isLoading ? (
            <StatePanel kind="loading" />
          ) : list.isError ? (
            <StatePanel kind="error" error={list.error} message="Failed to load releases." />
          ) : !list.data?.items.length ? (
            <StatePanel
              kind="empty"
              message="No releases in the cache yet. Click Sync now to populate it. If your Mender Server is unconfigured or the PAT is invalid, the worker will skip the run silently — fix the bootstrap on the System config page first."
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="min-w-full divide-y divide-slate-200 dark:divide-slate-800">
                <thead className="bg-slate-50 dark:bg-slate-950">
                  <tr>
                    <Th>Release</Th>
                    <Th>Device types</Th>
                    <Th>Artifacts</Th>
                    <Th>Modified</Th>
                    <Th>Last synced</Th>
                    <Th>Listing</Th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                  {list.data.items.map((r) => (
                    <tr key={r.name} className="hover:bg-slate-50 dark:hover:bg-slate-900">
                      <Td>
                        <code className="font-mono text-xs">{r.name}</code>
                      </Td>
                      <Td>
                        {r.device_types.length ? (
                          <span className="font-mono text-xs">
                            {r.device_types.join(", ")}
                          </span>
                        ) : (
                          <span className="text-slate-400">—</span>
                        )}
                      </Td>
                      <Td>{r.artifact_count}</Td>
                      <Td>
                        <span className="font-mono text-xs">
                          {formatTimestamp(r.modified_at)}
                        </span>
                      </Td>
                      <Td>
                        <span className="font-mono text-xs">
                          {formatTimestamp(r.last_synced_at)}
                        </span>
                      </Td>
                      <Td>
                        {wrapped.has(r.name) ? (
                          <Pill tone="success">in catalog</Pill>
                        ) : (
                          <Button
                            size="sm"
                            variant="secondary"
                            onClick={() =>
                              navigate(
                                `/listings?create=${encodeURIComponent(r.name)}`,
                              )
                            }
                          >
                            Create listing
                          </Button>
                        )}
                      </Td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </CardBody>
      </Card>
    </div>
  );
}

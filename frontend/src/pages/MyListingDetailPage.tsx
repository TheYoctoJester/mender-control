import { useMemo, useState } from "react";
import { Link, Navigate, useParams } from "react-router-dom";
import { useListMyListings } from "../lib/queries/myListings";
import { useListMyChannels } from "../lib/queries/myChannels";
import { useListMyDevices } from "../lib/queries/myDevices";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { DownloadDialog } from "../lib/ui/DownloadDialog";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";
import type { Listing } from "../lib/api/types";

// Read-only detail page for a single release listing. Same
// pattern as MyDeviceDetailPage: pull the visibility-filtered
// list the SPA already has (the API only returns listings the
// caller can deploy), find by id, and bounce on a miss. No new
// backend endpoint needed; the list query cache wins on most
// arrivals from /me/listings or /me/channels.
export function MyListingDetailPage() {
  const { id } = useParams<{ id: string }>();
  // page_size matches what MyListingsPage uses so the cache
  // hits when the user clicks a row there. A user only sees the
  // listings allowed by their channel subscriptions and device
  // types, which is well under the 50 cap on a real fleet.
  const listings = useListMyListings({ page_size: 50 });

  if (!id) return <Navigate to="/me/listings" replace />;
  if (listings.isLoading) {
    return <StatePanel kind="loading" />;
  }
  if (listings.isError) {
    return (
      <StatePanel kind="error" error={listings.error} message="Failed to load release." />
    );
  }

  const listing = listings.data?.items.find((l) => l.id === id);
  if (!listing) {
    // The id either belongs to a listing the caller can't see
    // (no channel subscription, no compatible device type) or
    // doesn't exist. Either way the list-view empty-state copy
    // is more helpful than a bare "not found".
    return <Navigate to="/me/listings" replace />;
  }
  return <ListingDetail listing={listing} />;
}

function ListingDetail({ listing }: { listing: Listing }) {
  const [deployOpen, setDeployOpen] = useState(false);
  const [downloadOpen, setDownloadOpen] = useState(false);

  // Surface which subscribed channels carry this listing. The
  // /me/channels endpoint already groups everything the caller
  // can see by channel; we just walk the response to find the
  // ones that include this id. Empty list is fine — the listing
  // might have just been detached and is still cached.
  const channels = useListMyChannels();
  const channelsCarrying = useMemo(() => {
    const out: { id: string; name: string }[] = [];
    for (const item of channels.data?.items ?? []) {
      if (item.listings.some((l) => l.id === listing.id)) {
        out.push({ id: item.channel.id, name: item.channel.name });
      }
    }
    return out;
  }, [channels.data?.items, listing.id]);

  // Owned device types feed the DownloadDialog so the artifact
  // picker only offers things the caller actually has hardware
  // for. Same shape as MyChannelsPage / MyListingsPage.
  const myDevices = useListMyDevices({ page_size: 200 });
  const ownedDeviceTypes = useMemo(
    () =>
      Array.from(
        new Set((myDevices.data?.items ?? []).map((d) => d.device_type).filter(Boolean)),
      ),
    [myDevices.data?.items],
  );

  return (
    <div className="flex flex-col gap-4">
      <div className="text-xs">
        <Link
          to="/me/listings"
          className="text-slate-500 hover:underline dark:text-slate-400"
        >
          ← All releases
        </Link>
      </div>

      <Card>
        <CardHeader>
          <div className="flex flex-wrap items-baseline justify-between gap-3">
            <div>
              <CardTitle>{listing.name}</CardTitle>
              <p className="text-xs text-slate-500 dark:text-slate-400">
                Mender release{" "}
                <code className="font-mono">{listing.mender_release_name}</code> · updated{" "}
                {formatTimestamp(listing.updated_at)}
              </p>
            </div>
            <div className="flex items-center gap-2">
              <Button variant="secondary" onClick={() => setDownloadOpen(true)}>
                Download
              </Button>
              <Button onClick={() => setDeployOpen(true)}>Deploy</Button>
            </div>
          </div>
        </CardHeader>
        <CardBody className="flex flex-col gap-3 text-sm">
          <Field label="Compatible device types">
            {listing.device_types.length ? (
              <div className="flex flex-wrap gap-1">
                {listing.device_types.map((t) => (
                  <Pill key={t} tone="neutral">
                    <span className="font-mono">{t}</span>
                  </Pill>
                ))}
              </div>
            ) : (
              <span className="text-slate-400">—</span>
            )}
          </Field>
          <Field label="Available via">
            {channels.isLoading ? (
              <span className="text-slate-400">…</span>
            ) : channelsCarrying.length === 0 ? (
              <span className="text-slate-400">—</span>
            ) : (
              <div className="flex flex-wrap gap-1">
                {channelsCarrying.map((c) => (
                  <Pill key={c.id} tone="success">
                    {c.name}
                  </Pill>
                ))}
              </div>
            )}
          </Field>
        </CardBody>
      </Card>

      {listing.description ? (
        <Card>
          <CardHeader>
            <CardTitle>Description</CardTitle>
          </CardHeader>
          <CardBody>
            <p className="whitespace-pre-wrap text-sm text-slate-700 dark:text-slate-200">
              {listing.description}
            </p>
          </CardBody>
        </Card>
      ) : null}

      <Card>
        <CardHeader>
          <CardTitle>Changelog</CardTitle>
          <p className="text-xs text-slate-500 dark:text-slate-400">
            What changed since the previous release. Edited by your admin when the listing
            was created.
          </p>
        </CardHeader>
        <CardBody>
          {listing.changelog ? (
            <pre className="whitespace-pre-wrap rounded-md bg-slate-100 p-3 text-xs text-slate-800 dark:bg-slate-950 dark:text-slate-200">
              {listing.changelog}
            </pre>
          ) : (
            <p className="text-xs text-slate-500 dark:text-slate-400">
              Your admin hasn't filled in a changelog for this release.
            </p>
          )}
        </CardBody>
      </Card>

      <DeployDialog
        open={deployOpen}
        release={listing}
        onClose={() => setDeployOpen(false)}
      />
      <DownloadDialog
        open={downloadOpen}
        release={listing}
        scope="me"
        ownedDeviceTypes={ownedDeviceTypes}
        onClose={() => setDownloadOpen(false)}
      />
    </div>
  );
}

function Field({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex flex-col gap-1">
      <span className="text-xs uppercase tracking-wide text-slate-500">{label}</span>
      <span className="text-sm">{children}</span>
    </div>
  );
}

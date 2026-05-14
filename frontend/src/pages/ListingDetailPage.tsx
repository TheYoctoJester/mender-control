import { useState } from "react";
import { Link, Navigate, useNavigate, useParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { listingKeys, useDeleteListing, useGetListing } from "../lib/queries/channels";
import { ApiError } from "../lib/api/client";
import { Button } from "../lib/ui/Button";
import { Card, CardBody, CardHeader, CardTitle } from "../lib/ui/Card";
import { useConfirm } from "../lib/ui/ConfirmDialog";
import { DeployDialog } from "../lib/ui/DeployDialog";
import { DownloadDialog } from "../lib/ui/DownloadDialog";
import { ImageUploader } from "../lib/ui/ImageUploader";
import { StatePanel } from "../lib/ui/StatePanel";
import { Pill } from "../lib/ui/Status";
import { formatTimestamp } from "../lib/format";
import type { Listing } from "../lib/api/types";

// Admin parity for /me/listings/:id. Same shape as the end-user
// detail page so an admin showing "this is what foo sees" against
// the admin's own view doesn't reveal an asymmetric layout. The
// admin view drops the "Available via" channel pills (admins use
// /channels for that axis) and adds Delete in their place; Edit
// stays on /listings so the pre-existing edit dialog isn't
// duplicated. Audit trail link surfaces the listing's history.
export function ListingDetailPage() {
  const { id } = useParams<{ id: string }>();
  const detail = useGetListing(id);
  if (!id) return <Navigate to="/listings" replace />;
  if (detail.isLoading) return <StatePanel kind="loading" />;
  if (detail.isError) {
    return (
      <StatePanel kind="error" error={detail.error} message="Failed to load listing." />
    );
  }
  if (!detail.data) return <Navigate to="/listings" replace />;
  return <ListingDetail listing={detail.data} />;
}

function ListingDetail({ listing }: { listing: Listing }) {
  const navigate = useNavigate();
  const qc = useQueryClient();
  const confirm = useConfirm();
  const del = useDeleteListing();
  const [deployOpen, setDeployOpen] = useState(false);
  const [downloadOpen, setDownloadOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function onDelete() {
    const ok = await confirm({
      title: "Delete listing?",
      body: (
        <>
          Delete the listing <code className="font-mono">{listing.name}</code>?
          The wrapped Mender release stays untouched.
        </>
      ),
      confirmLabel: "Delete",
      tone: "danger",
    });
    if (!ok) return;
    setError(null);
    try {
      await del.mutateAsync(listing.id);
      navigate("/listings", { replace: true });
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not delete.");
        return;
      }
      setError("Could not delete. Network error?");
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="text-xs">
        <Link to="/listings" className="text-slate-500 hover:underline dark:text-slate-400">
          ← All listings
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
              <Button variant="ghost" onClick={() => void onDelete()} disabled={del.isPending}>
                {del.isPending ? "Deleting…" : "Delete"}
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardBody className="flex flex-col gap-3 text-sm">
          {error ? (
            <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
              {error}
            </div>
          ) : null}
          <ImageUploader
            label="Image"
            endpoint={`/api/v1/listings/${listing.id}/image`}
            currentUrl={listing.image_url}
            maxEdgeHint={512}
            onChange={() => {
              void qc.invalidateQueries({ queryKey: listingKeys.all });
            }}
          />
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
          <div className="flex items-center justify-end gap-3 text-xs">
            <Link
              to={`/audit?subject_type=listing&subject_id=${listing.id}`}
              className="text-slate-500 hover:underline dark:text-slate-400"
            >
              Audit trail →
            </Link>
          </div>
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
            Edit on the <Link to="/listings" className="underline">listings page</Link> if you
            need to change the wording.
          </p>
        </CardHeader>
        <CardBody>
          {listing.changelog ? (
            <pre className="whitespace-pre-wrap rounded-md bg-slate-100 p-3 text-xs text-slate-800 dark:bg-slate-950 dark:text-slate-200">
              {listing.changelog}
            </pre>
          ) : (
            <p className="text-xs text-slate-500 dark:text-slate-400">No changelog set.</p>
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
        scope="admin"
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

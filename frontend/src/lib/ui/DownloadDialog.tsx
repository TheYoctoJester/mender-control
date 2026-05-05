import { useEffect, useRef, useState } from "react";
import { useDownloadListingArtifact } from "../queries/artifacts";
import { useAuth } from "../auth/hooks";
import { isAdminLike } from "../auth/routes";
import { ApiError } from "../api/client";
import { formatTimestamp } from "../format";
import { Button } from "./Button";
import { Dialog } from "./Dialog";
import { Field, Select } from "./Input";
import type { Listing } from "../api/types";

type Props = {
  open: boolean;
  onClose: () => void;
  release: Listing | null;
  // scope decides which endpoint we hit. The same dialog serves
  // both shells; admin pages pass "admin", end-user pages pass
  // "me". Default "me" because the end-user variant is the
  // headline use case for standalone-mode installs.
  scope?: "admin" | "me";
  // ownedDeviceTypes optionally narrows the picker for end-user
  // callers: they can only download for device types they own
  // (the backend enforces the same rule, this just keeps the UI
  // honest).
  ownedDeviceTypes?: string[];
};

// DownloadDialog mints a signed URL from Mender Server and opens
// it in a new tab. If the listing targets a single device type the
// dialog auto-submits on open; if multiple, the user picks which
// one. window.open() may be popup-blocked when the await chain
// stretches past the user gesture; we detect a null return and
// surface the fallback link instead of pretending success.
export function DownloadDialog({ open, onClose, release, scope, ownedDeviceTypes }: Props) {
  const { user, adminOrganizationIDs } = useAuth();
  // Default to the admin scope only when the caller didn't pass
  // one explicitly. Use isAdminLike (platform admin OR org admin)
  // rather than the bare "platform_admin" check; an org admin
  // dropping the scope prop deserves the admin endpoint, not a
  // silent narrow to /me/* that 404s on org-scoped listings.
  const adminLike = isAdminLike({ role: user?.role, adminOrganizationIDs });
  const effectiveScope: "admin" | "me" = scope ?? (adminLike ? "admin" : "me");
  const download = useDownloadListingArtifact(effectiveScope);

  const candidates = release
    ? effectiveScope === "me" && ownedDeviceTypes
      ? release.device_types.filter((t) => ownedDeviceTypes.includes(t))
      : release.device_types
    : [];
  const [selected, setSelected] = useState<string>("");
  const [status, setStatus] = useState<"idle" | "fetching" | "ready" | "error">("idle");
  const [error, setError] = useState<string | null>(null);
  // popupBlocked tracks whether window.open was rejected so the
  // ready-state copy reflects reality instead of claiming the
  // download started in a tab that never opened.
  const [popupBlocked, setPopupBlocked] = useState(false);
  const [result, setResult] = useState<{ url: string; filename: string; expiresAt: string } | null>(
    null,
  );

  // Auto-submit on open when there's exactly one candidate device
  // type. The ref guards against re-firing if the parent re-renders
  // the dialog open with the same release id.
  const autoSubmittedRef = useRef<string | null>(null);

  useEffect(() => {
    if (open) {
      setStatus("idle");
      setError(null);
      setResult(null);
      setPopupBlocked(false);
      setSelected(candidates.length === 1 ? candidates[0] : "");
      if (release && candidates.length === 1 && autoSubmittedRef.current !== release.id) {
        autoSubmittedRef.current = release.id;
        // Defer to next tick so the dialog mounts before the
        // (potentially slow) network call kicks off.
        setTimeout(() => void onDownload(candidates[0]), 0);
      }
      if (!open) autoSubmittedRef.current = null;
    } else {
      autoSubmittedRef.current = null;
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, release?.id]);

  if (!release) return null;

  async function onDownload(deviceType: string) {
    if (!release) return;
    setError(null);
    setPopupBlocked(false);
    setStatus("fetching");
    try {
      const dl = await download.mutateAsync({ listingID: release.id, deviceType });
      setResult({ url: dl.url, filename: dl.filename, expiresAt: dl.expires_at });
      setStatus("ready");
      // Open the signed URL in a new tab. Some browsers block
      // window.open() if it's not in direct response to a click —
      // the await above breaks that chain in some flows. Detect
      // the null return and tell the user to click the fallback
      // link instead of falsely claiming the tab opened.
      const win = window.open(dl.url, "_blank", "noopener,noreferrer");
      if (!win) setPopupBlocked(true);
    } catch (err) {
      if (err instanceof ApiError) {
        setError(err.message || "Could not get download link.");
      } else {
        setError("Could not get download link. Network error?");
      }
      setStatus("error");
    }
  }

  const showPicker = candidates.length !== 1;

  return (
    <Dialog
      open={open}
      onOpenChange={(o) => {
        if (!o) onClose();
      }}
      title={`Download ${release.name}`}
      description={
        candidates.length === 0
          ? "This listing has no device types you can download for."
          : `Mender release ${release.mender_release_name}. Download the .mender artifact and run "mender install <file>" on the device.`
      }
    >
      <div className="flex flex-col gap-3">
        {showPicker && candidates.length > 0 ? (
          <Field
            label="Device type"
            htmlFor="dl-device-type"
            hint="Pick the architecture matching the device you'll install on."
          >
            <Select
              id="dl-device-type"
              value={selected}
              onChange={(e) => setSelected(e.target.value)}
            >
              <option value="">Select…</option>
              {candidates.map((t) => (
                <option key={t} value={t}>
                  {t}
                </option>
              ))}
            </Select>
          </Field>
        ) : null}

        {status === "ready" && result ? (
          popupBlocked ? (
            <div className="rounded-md border border-amber-300 bg-amber-50 p-3 text-xs text-amber-900 dark:border-amber-900 dark:bg-amber-950 dark:text-amber-100">
              <div>
                Your browser blocked the new tab.{" "}
                <a className="font-medium underline" href={result.url} rel="noopener noreferrer" target="_blank">
                  Click to open the download
                </a>
                .
              </div>
              <div className="mt-1">
                <code className="font-mono">{result.filename}</code> — link expires{" "}
                <span className="font-mono">{formatTimestamp(result.expiresAt)}</span>
              </div>
            </div>
          ) : (
            <div className="rounded-md border border-emerald-300 bg-emerald-50 p-3 text-xs text-emerald-900 dark:border-emerald-900 dark:bg-emerald-950 dark:text-emerald-100">
              <div>
                Download started in a new tab.{" "}
                <a className="underline" href={result.url} rel="noopener noreferrer" target="_blank">
                  Click here
                </a>{" "}
                if it didn't open.
              </div>
              <div className="mt-1">
                <code className="font-mono">{result.filename}</code> — link expires{" "}
                <span className="font-mono">{formatTimestamp(result.expiresAt)}</span>
              </div>
            </div>
          )
        ) : null}

        {error ? (
          <div className="rounded-md border border-red-300 bg-red-50 p-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950 dark:text-red-300">
            {error}
          </div>
        ) : null}

        <div className="flex items-center justify-end gap-2 pt-1">
          <Button type="button" variant="secondary" onClick={onClose}>
            Close
          </Button>
          <Button
            type="button"
            disabled={
              status === "fetching" ||
              candidates.length === 0 ||
              (showPicker && !selected)
            }
            onClick={() => void onDownload(showPicker ? selected : candidates[0])}
          >
            {status === "fetching" ? "Fetching link…" : status === "ready" ? "Download again" : "Download"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

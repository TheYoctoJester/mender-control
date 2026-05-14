import { useRef, useState } from "react";
import { ApiError, apiRequest, apiUpload } from "../api/client";
import { Button } from "./Button";
import { cn } from "./cn";

// ImageUploader is the reusable controlled file-input used for the
// branding logo and every entity avatar (org / device / channel /
// listing). The component owns no caching of its own — the parent
// supplies the currently-displayed image URL and an onChange
// callback that the parent uses to invalidate its query data.
//
// Server contract:
//   - PUT {endpoint} (multipart/form-data, field "file") returns the
//     uploaded image's metadata, including the canonical URL.
//   - DELETE {endpoint} clears the assignment; returns 204.
//
// Both methods are CSRF-protected via the mc_csrf cookie which
// apiUpload / apiRequest replay into the X-CSRF-Token header.
export type ImageUploaderProps = {
  // Currently-rendered URL. null shows the empty-state placeholder.
  currentUrl: string | null;
  // Same-origin PUT/DELETE target — e.g. "/api/v1/system/branding-logo"
  // or "/api/v1/organizations/<id>/image".
  endpoint: string;
  // Hint shown next to the picker. Server enforces the actual cap.
  maxEdgeHint?: number;
  // Forwards every user-driven mutation to the parent so it can
  // refetch / re-render. The parent is also responsible for
  // re-invalidating any list query that surfaces this entity.
  onChange?: () => void;
  // If true, hide the Choose/Remove buttons. The thumbnail still
  // renders.
  disabled?: boolean;
  // Plain-text label rendered above the picker. Keeps the component
  // visually consistent with the rest of the Field/Input form
  // controls.
  label?: string;
  className?: string;
};

export function ImageUploader({
  currentUrl,
  endpoint,
  maxEdgeHint,
  onChange,
  disabled = false,
  label = "Image",
  className,
}: ImageUploaderProps) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handlePick(e: React.ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    e.target.value = ""; // allow re-selecting the same file
    if (!file) return;
    setBusy(true);
    setError(null);
    try {
      await apiUpload(endpoint, file, "PUT");
      onChange?.();
    } catch (err) {
      setError(humanise(err));
    } finally {
      setBusy(false);
    }
  }

  async function handleRemove() {
    setBusy(true);
    setError(null);
    try {
      await apiRequest(endpoint, { method: "DELETE" });
      onChange?.();
    } catch (err) {
      setError(humanise(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className={cn("flex flex-col gap-2", className)}>
      <span className="text-sm font-medium text-slate-700 dark:text-slate-300">{label}</span>
      <div className="flex items-center gap-3">
        <div
          className={cn(
            "flex h-16 w-16 shrink-0 items-center justify-center overflow-hidden rounded-md border border-slate-200 bg-slate-50 dark:border-slate-700 dark:bg-slate-900",
          )}
        >
          {currentUrl ? (
            <img src={currentUrl} alt="" className="h-full w-full object-cover" />
          ) : (
            <span className="text-xs text-slate-400">none</span>
          )}
        </div>
        <input
          ref={inputRef}
          type="file"
          accept="image/png,image/jpeg,image/gif,image/webp"
          className="hidden"
          onChange={handlePick}
          disabled={disabled || busy}
        />
        <div className="flex flex-col gap-1">
          <div className="flex gap-2">
            <Button
              variant="secondary"
              size="sm"
              type="button"
              disabled={disabled || busy}
              onClick={() => inputRef.current?.click()}
            >
              {currentUrl ? "Replace" : "Choose image"}
            </Button>
            {currentUrl ? (
              <Button
                variant="ghost"
                size="sm"
                type="button"
                disabled={disabled || busy}
                onClick={handleRemove}
              >
                Remove
              </Button>
            ) : null}
          </div>
          {maxEdgeHint ? (
            <p className="text-xs text-slate-500 dark:text-slate-400">
              PNG, JPEG, GIF or WebP. Server resizes to {maxEdgeHint}px max edge.
            </p>
          ) : null}
        </div>
      </div>
      {error ? <p className="text-xs text-red-600 dark:text-red-400">{error}</p> : null}
    </div>
  );
}

// EntityThumb is a small avatar for list rows. Returns a placeholder
// box when no image is set so the row's left edge stays aligned with
// rows that do have a thumbnail.
export function EntityThumb({ url, alt }: { url: string | null | undefined; alt?: string }) {
  if (!url) {
    return (
      <span
        aria-hidden
        className="inline-block h-6 w-6 shrink-0 rounded bg-slate-100 dark:bg-slate-800"
      />
    );
  }
  return (
    <img
      src={url}
      alt={alt ?? ""}
      className="inline-block h-6 w-6 shrink-0 rounded object-cover"
      onError={(e) => {
        (e.currentTarget as HTMLImageElement).style.visibility = "hidden";
      }}
    />
  );
}

function humanise(err: unknown): string {
  if (err instanceof ApiError) {
    switch (err.status) {
      case 413:
        return "Image is too large.";
      case 415:
        return "Unsupported image type — use PNG, JPEG, GIF or WebP.";
      case 422:
        return err.body?.message ?? "Could not process that image.";
      case 403:
        return "You don't have permission to change this image.";
      case 404:
        return "Target not found.";
      default:
        return err.body?.message ?? err.message ?? "Upload failed.";
    }
  }
  return err instanceof Error ? err.message : "Upload failed.";
}

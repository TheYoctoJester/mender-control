import { useMutation } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { ArtifactDownload } from "../api/types";

// useDownloadListingArtifact wraps the GET /listings/{id}/artifact
// (admin) and /me/listings/{id}/artifact (end-user) endpoints. It's
// a useMutation rather than a useQuery because each click is a
// fresh side-effecting call: Mender Server returns a short-lived
// signed URL we want to mint just-in-time, never cache.
//
// The hook auto-detects the right path from the caller-supplied
// scope ("admin" or "me") so the same component can serve both
// shells.
export function useDownloadListingArtifact(scope: "admin" | "me") {
  return useMutation({
    mutationFn: ({ listingID, deviceType }: { listingID: string; deviceType: string }) => {
      const base = scope === "admin" ? "/api/v1/listings" : "/api/v1/me/listings";
      return apiRequest<ArtifactDownload>(`${base}/${listingID}/artifact`, {
        query: { device_type: deviceType },
      });
    },
  });
}

import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { Branding } from "../api/types";

export const brandingKey = ["branding"] as const;

// Defaults match index.css and the migration's seed values; if the
// network call to /api/v1/branding fails, the SPA still renders in
// the canonical mender.io identity rather than an empty/black UI.
const fallback: Branding = {
  product_name: "Mender Control",
  primary_color: "#921267",
  secondary_color: "#01869E",
  logo_url: "",
};

// useBranding fetches the public branding from /api/v1/branding.
// Components consuming it can rely on a non-undefined value via the
// returned `branding` field — we fall back to the compile-time
// defaults until the network call resolves so the UI never flashes
// an empty header.
export function useBranding() {
  const q = useQuery({
    queryKey: brandingKey,
    queryFn: ({ signal }) => apiRequest<Branding>("/api/v1/branding", { signal }),
    staleTime: 60_000,
  });
  return {
    ...q,
    branding: q.data ?? fallback,
  };
}

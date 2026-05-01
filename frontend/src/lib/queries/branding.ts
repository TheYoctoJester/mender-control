import { useQuery } from "@tanstack/react-query";
import { apiRequest } from "../api/client";
import type { Branding } from "../api/types";

export const brandingKey = ["branding"] as const;

const fallback: Branding = {
  product_name: "Mender Control",
  primary_color: "#000000",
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

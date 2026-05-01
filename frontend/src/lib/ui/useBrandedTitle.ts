import { useEffect } from "react";
import { useBranding } from "../queries/branding";

// useBrandedTitle pushes the configured product name into the
// document title; mounted once at the app root so every page picks
// up the same label.
export function useBrandedTitle() {
  const { branding } = useBranding();
  useEffect(() => {
    if (typeof document !== "undefined") {
      document.title = branding.product_name;
    }
  }, [branding.product_name]);
}

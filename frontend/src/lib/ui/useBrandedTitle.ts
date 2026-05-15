import { useEffect } from "react";
import { useLocation } from "react-router-dom";
import { useBranding } from "../queries/branding";

// pageTitleFor maps a pathname to a human page label. Anything
// unmatched falls back to the brand name alone, so a route not
// listed here still renders sensibly.
function pageTitleFor(path: string): string | null {
  if (path.startsWith("/me/devices")) return "My devices";
  if (path.startsWith("/me/channels")) return "Releases";
  if (path.startsWith("/me/listings")) return "All releases";
  if (path.startsWith("/me/audit")) return "Activity";
  if (path.startsWith("/me/deployments")) return "My deployments";
  if (path.startsWith("/me/profile")) return "Profile";
  if (path.startsWith("/login")) return "Sign in";
  if (path.startsWith("/overview")) return "Overview";
  if (path.startsWith("/inbox")) return "Inbox";
  if (path.startsWith("/devices")) return "Devices";
  if (path.startsWith("/users")) return "Users";
  if (path.startsWith("/audit")) return "Audit log";
  if (path.startsWith("/channels")) return "Channels";
  if (path.startsWith("/listings")) return "Listings";
  if (path.startsWith("/organizations")) return "Organizations";
  if (path.startsWith("/deployments")) return "Deployments";
  if (path.startsWith("/system/mender/releases")) return "Mender releases";
  if (path.startsWith("/system/mender")) return "Mender bootstrap";
  if (path.startsWith("/system")) return "System config";
  return null;
}

// useBrandedTitle pushes "<page> — <product>" into the document
// title so the browser's tab strip distinguishes the dozen pages a
// stakeholder may juggle during a demo. Mounted at the app root.
export function useBrandedTitle() {
  const { branding } = useBranding();
  const location = useLocation();
  useEffect(() => {
    if (typeof document === "undefined") return;
    const page = pageTitleFor(location.pathname);
    // Admin can clear the product name; fall back to "Mender" so the
    // browser tab never reads "Devices — " or sits empty.
    const product = branding.product_name || "Mender";
    document.title = page ? `${page} — ${product}` : product;
  }, [branding.product_name, location.pathname]);
}

import { Link } from "react-router-dom";
import { useAuth } from "../auth/hooks";
import { roleHome } from "../auth/routes";
import { useBranding } from "../queries/branding";
import { cn } from "./cn";

// BrandLogo renders the configured logo + product name as a link
// to the caller's role-default home (platform admin → /overview,
// org admin → /devices, regular user → /me/devices). Used by both
// shell headers; they import this instead of building one
// themselves so a future logo refresh only needs to change one
// file.
//
// Rendering tiers (in priority order):
// 1. Admin uploaded a custom logo → render <img>, plus product_name
//    text beside it when set (uploads are usually icon-only marks).
// 2. No custom logo and product_name is empty → render the bundled
//    official Mender logo on its own. This is the "I want just a
//    logo" opt-in: admin cleared the name and accepts the Mender
//    brand mark as the identity.
// 3. No custom logo, product_name set (incl. the seed default
//    "Mender Control") → render the product_name as text. Showing
//    the bundled Mender mark alongside an admin-chosen name would
//    silently rebrand toward Mender and drop wording the admin kept
//    (e.g. the "Control" of "Mender Control").
export function BrandLogo({ className }: { className?: string }) {
  const { branding } = useBranding();
  const { user, adminOrganizationIDs } = useAuth();
  const home = roleHome({ role: user?.role, adminOrganizationIDs });
  const useBundledMark = !branding.logo_url && branding.product_name === "";

  return (
    <Link
      to={home}
      aria-label={branding.product_name || "Mender"}
      className={cn(
        "flex items-center gap-2 rounded-md outline-none focus-visible:ring-2 focus-visible:ring-brand-secondary",
        className,
      )}
    >
      {branding.logo_url ? (
        <img
          src={branding.logo_url}
          alt=""
          aria-hidden
          className="h-7 w-auto"
          onError={(e) => {
            // Hide a broken image rather than leaving a busted icon
            // next to the name.
            (e.currentTarget as HTMLImageElement).style.display = "none";
          }}
        />
      ) : useBundledMark ? (
        <img
          src="/mender-logo.svg"
          alt="Mender"
          className="h-7 w-auto"
          onError={(e) => {
            (e.currentTarget as HTMLImageElement).style.display = "none";
          }}
        />
      ) : (
        <span className="font-display text-base font-bold tracking-tight text-ink dark:text-slate-100">
          {branding.product_name}
        </span>
      )}
      {branding.logo_url && branding.product_name ? (
        <span className="font-display text-sm font-semibold tracking-tight text-ink dark:text-slate-100">
          {branding.product_name}
        </span>
      ) : null}
    </Link>
  );
}

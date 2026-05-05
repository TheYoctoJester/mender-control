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
// Three rendering tiers (in priority order):
// 1. Admin uploaded a custom logo via /system/config → render <img>.
// 2. No custom logo, product_name still the default → render the
//    bundled "Mender Control" wordmark SVG (no separate text).
// 3. No custom logo and product_name has been customised → render
//    just the product_name as text (admin chose a non-default name
//    but no logo, so wordmark would lie).
export function BrandLogo({ className }: { className?: string }) {
  const { branding } = useBranding();
  const { user, adminOrganizationIDs } = useAuth();
  const home = roleHome({ role: user?.role, adminOrganizationIDs });
  const isDefaultName = branding.product_name === "Mender Control";

  return (
    <Link
      to={home}
      aria-label={branding.product_name}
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
      ) : isDefaultName ? (
        <img
          src="/mender-control-wordmark.svg"
          alt={branding.product_name}
          className="h-7 w-auto"
        />
      ) : (
        <span className="font-display text-base font-bold tracking-tight text-ink dark:text-slate-100">
          {branding.product_name}
        </span>
      )}
      {/* When a custom image logo ships, also show the product name
          next to it — admins typically upload an icon-only mark. */}
      {branding.logo_url ? (
        <span className="font-display text-sm font-semibold tracking-tight text-ink dark:text-slate-100">
          {branding.product_name}
        </span>
      ) : null}
    </Link>
  );
}

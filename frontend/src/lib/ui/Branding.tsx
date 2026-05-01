import { Link } from "react-router-dom";
import { useAuth } from "../auth/hooks";
import { roleHome } from "../auth/routes";
import { useBranding } from "../queries/branding";
import { cn } from "./cn";

// BrandLogo renders the configured logo + product name as a link
// to the user's role-default home (admin → /devices, end_user →
// /me/devices). Used by both shell headers; they import this
// instead of building one themselves so a future logo refresh
// only needs to change one file.
export function BrandLogo({ className }: { className?: string }) {
  const { branding } = useBranding();
  const { user } = useAuth();
  const home = roleHome(user?.role);

  return (
    <Link
      to={home}
      aria-label={branding.product_name}
      className={cn(
        "flex items-center gap-2 rounded-md outline-none focus-visible:ring-2 focus-visible:ring-slate-500",
        className,
      )}
    >
      {branding.logo_url ? (
        <img
          src={branding.logo_url}
          alt=""
          aria-hidden
          className="h-6 w-auto"
          onError={(e) => {
            // Hide a broken image rather than leaving a busted icon
            // next to the name.
            (e.currentTarget as HTMLImageElement).style.display = "none";
          }}
        />
      ) : null}
      <span className="text-sm font-semibold tracking-tight text-slate-900 dark:text-slate-100">
        {branding.product_name}
      </span>
    </Link>
  );
}

import { useBranding } from "../queries/branding";
import { cn } from "./cn";

// BrandLogo renders the configured logo + product name in a way the
// SPA shell headers can drop into their left-hand slot. If a logo
// URL is set, it renders before the name; otherwise the name alone
// fills the slot.
export function BrandLogo({ className }: { className?: string }) {
  const { branding } = useBranding();
  return (
    <span className={cn("flex items-center gap-2", className)}>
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
    </span>
  );
}

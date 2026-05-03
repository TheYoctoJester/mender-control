import { useEffect } from "react";
import { useBranding } from "../queries/branding";

// Maps the customer-admin's branding.primary_color and
// branding.secondary_color into four CSS custom properties on
// :root, which the Tailwind theme exposes as `bg-brand`,
// `text-brand-fg`, `text-brand-secondary`, etc.
//
//   --mc-brand               — primary hex verbatim (CTA fill)
//   --mc-brand-fg            — black or white for primary contrast
//   --mc-brand-secondary     — secondary hex (links, outlines)
//   --mc-brand-secondary-fg  — black or white for secondary contrast
//
// Falls back to mender's magenta + teal while the branding query
// loads, matching the compile-time fallback in
// lib/queries/branding.ts and the seed values in index.css.
export function useBrandTheme() {
  const { branding } = useBranding();
  useEffect(() => {
    if (typeof document === "undefined") return;
    const root = document.documentElement;
    const primary = normalizeHex(branding.primary_color) ?? "#921267";
    const secondary = normalizeHex(branding.secondary_color) ?? "#01869e";
    root.style.setProperty("--mc-brand", primary);
    root.style.setProperty("--mc-brand-fg", pickForeground(primary));
    root.style.setProperty("--mc-brand-secondary", secondary);
    root.style.setProperty("--mc-brand-secondary-fg", pickForeground(secondary));
  }, [branding.primary_color, branding.secondary_color]);
}

function normalizeHex(input: string): string | null {
  if (!input) return null;
  const s = input.trim();
  // Accept #rgb, #rrggbb. Anything else is rejected and we fall back.
  if (!/^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/.test(s)) return null;
  if (s.length === 4) {
    const r = s[1];
    const g = s[2];
    const b = s[3];
    return `#${r}${r}${g}${g}${b}${b}`.toLowerCase();
  }
  return s.toLowerCase();
}

// Picks black or white as the contrasting foreground for the given
// hex color. Uses the WCAG relative-luminance threshold so the
// outcome matches what an accessibility audit would say. Inputs are
// assumed valid 7-char hex (#rrggbb).
function pickForeground(hex: string): string {
  const r = parseInt(hex.slice(1, 3), 16) / 255;
  const g = parseInt(hex.slice(3, 5), 16) / 255;
  const b = parseInt(hex.slice(5, 7), 16) / 255;
  const lin = (c: number) => (c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4));
  const luminance = 0.2126 * lin(r) + 0.7152 * lin(g) + 0.0722 * lin(b);
  // 0.179 is the threshold WCAG uses to flip foreground; works
  // empirically for buttons on a brand background.
  return luminance > 0.179 ? "#000000" : "#ffffff";
}

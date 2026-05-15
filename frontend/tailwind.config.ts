import type { Config } from "tailwindcss";

// The system fonts come last as a fallback so the SPA stays
// readable when fonts.googleapis.com is unreachable.
const fallbackSans = [
  "ui-sans-serif",
  "system-ui",
  "-apple-system",
  "Segoe UI",
  "Roboto",
  "sans-serif",
];

export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  // Dark mode is gated on a `dark` class on <html> so the user-menu
  // theme switch (Light/Dark/Auto) can override the OS preference.
  // The class is applied by a small inline bootstrap in index.html
  // before React mounts (FOUC-safe), then kept in sync at runtime by
  // useTheme().
  darkMode: "class",
  theme: {
    extend: {
      fontFamily: {
        // Body type. Red Hat Text loaded via @import in index.css.
        sans: ["Red Hat Text", ...fallbackSans],
        // Heading type. Reach via the `font-display` utility.
        display: ["Red Hat Display", ...fallbackSans],
        mono: ["Red Hat Mono", "ui-monospace", "SFMono-Regular", "Menlo", "monospace"],
      },
      colors: {
        // Whitelabel hooks driven by useBrandTheme(); see
        // lib/ui/useBrandTheme.ts. The CSS custom properties are
        // set on :root from the live system_config.branding values.
        //
        // The rebrand to mender.io's identity introduces a second
        // axis: brand (magenta) for CTAs and brand-secondary (teal)
        // for links / secondary outlines. ink and ink-soft pin the
        // heading and body text colors so the chrome reads as
        // mender's slate-teal rather than pure black/gray.
        brand: "var(--mc-brand)",
        "brand-fg": "var(--mc-brand-fg)",
        "brand-secondary": "var(--mc-brand-secondary)",
        "brand-secondary-fg": "var(--mc-brand-secondary-fg)",
        ink: "var(--mc-ink)",
        "ink-soft": "var(--mc-ink-soft)",
      },
      borderRadius: {
        // 4px — match mender.io's button radius without forcing a
        // global redefinition of `md`.
        brand: "0.25rem",
      },
    },
  },
  plugins: [],
} satisfies Config;

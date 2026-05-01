import type { Config } from "tailwindcss";

export default {
  content: ["./index.html", "./src/**/*.{ts,tsx}"],
  theme: {
    extend: {
      fontFamily: {
        sans: [
          "ui-sans-serif",
          "system-ui",
          "-apple-system",
          "Segoe UI",
          "Roboto",
          "sans-serif",
        ],
        mono: ["ui-monospace", "SFMono-Regular", "Menlo", "monospace"],
      },
      colors: {
        // Whitelabel hooks driven by useBrandTheme(); see
        // lib/ui/useBrandTheme.ts. The CSS custom properties are
        // set on :root from the live system_config.branding values.
        // bg-brand / text-brand-fg are the canonical primary-button
        // and active-nav surface; brand-fg is computed for contrast.
        brand: "var(--mc-brand)",
        "brand-fg": "var(--mc-brand-fg)",
      },
    },
  },
  plugins: [],
} satisfies Config;

/// <reference types="vitest" />
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// During development, Vite serves on :5173 and proxies same-origin paths
// to the API on :8080. The SPA is same-origin in production (the API
// binary serves the bundle), so we mirror that topology in dev to keep
// the cookie/CSRF model identical. Adding CORS is forbidden per
// docs/planning/05-api-spec.md §1.
const apiTarget = process.env.MC_API_TARGET ?? "http://localhost:8080";

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": { target: apiTarget, changeOrigin: false },
      "/healthz": { target: apiTarget, changeOrigin: false },
      "/readyz": { target: apiTarget, changeOrigin: false },
    },
  },
  build: {
    outDir: "dist",
    sourcemap: true,
    target: "es2022",
  },
  test: {
    environment: "jsdom",
    setupFiles: ["./src/test/setup.ts"],
    globals: true,
    css: false,
  },
});

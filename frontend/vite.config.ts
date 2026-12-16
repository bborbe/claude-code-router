import { defineConfig } from "vitest/config";
import react from "@vitejs/plugin-react";

// The page is served at the router root by the Go router, so the build's
// base is / and its hashed assets resolve under /assets/ — the same
// subtree the page handler serves.
export default defineConfig({
  base: "/",
  plugins: [react()],
  build: { outDir: "dist", emptyOutDir: true },
  server: {
    proxy: { "/api": "http://127.0.0.1:8788" },
  },
  test: {
    environment: "jsdom",
    globals: true,
    setupFiles: ["./src/setupTests.ts"],
    exclude: ["node_modules/**", "dist/**"],
  },
});

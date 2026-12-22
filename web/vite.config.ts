import react from "@vitejs/plugin-react";
import { defineConfig } from "vitest/config";

const gameServer = "http://127.0.0.1:8080";

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    strictPort: true,
    // Same-origin in development, so session cookies work as they do in production.
    proxy: {
      "/api": gameServer,
      "/ws": { target: gameServer, ws: true },
    },
  },
  test: {
    environment: "jsdom",
    coverage: {
      include: ["src/**/*.{ts,tsx}"],
      exclude: ["src/net/gen/**", "src/**/*.test.{ts,tsx}"],
      thresholds: { statements: 90, branches: 90, functions: 90, lines: 90 },
    },
  },
});

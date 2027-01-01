import react from "@vitejs/plugin-react";
import { loadEnv } from "vite";
import { defineConfig } from "vitest/config";

// The browser tests set these, so they can run beside `make dev`.
const env = loadEnv("", ".", ["WEB_PORT", "WEB_CACHE_DIR", "GAME_SERVER_URL"]);
const port = Number(env.WEB_PORT || 5173);
const gameServer = env.GAME_SERVER_URL || "http://127.0.0.1:8080";

export default defineConfig({
  // Vite allows one development server per cache directory.
  cacheDir: env.WEB_CACHE_DIR || undefined,
  // The names of goods, nations, technologies and events become links, see src/features/encyclopedia/jsx.
  plugins: [react({ jsxImportSource: "#names" })],
  // Phaser is one chunk of about 1.55 MB, loaded only with a match. Warn about anything larger.
  build: { chunkSizeWarningLimit: 1700 },
  server: {
    port,
    strictPort: true,
    // Same-origin in development, so session cookies work as they do in production.
    proxy: {
      "/api": gameServer,
      "/ws": { target: gameServer, ws: true },
    },
  },
  test: {
    environment: "jsdom",
    // Every text in every test comes from the translation files, and every name opens its page. No key of React is a text.
    globalSetup: ["src/i18n/check/setupLiterals.ts"],
    setupFiles: [
      "src/i18n/testTexts.ts",
      "src/i18n/testKeys.ts",
      "src/features/encyclopedia/testNames.ts",
    ],
    // Otherwise style sheets read as empty, and app.css.test.ts could not check the colors.
    css: true,
    coverage: {
      include: ["src/**/*.{ts,tsx}", "scripts/**/*.ts"],
      exclude: [
        "src/net/gen/**",
        "**/*.test.{ts,tsx}",
        // Only writes to disk what the tested functions return.
        "scripts/make-*.ts",
      ],
      thresholds: { statements: 90, branches: 90, functions: 90, lines: 90 },
    },
  },
});

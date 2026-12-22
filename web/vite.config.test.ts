// @vitest-environment node
import { afterEach, expect, test, vi } from "vitest";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.resetModules();
});

async function loadConfig() {
  return (await import("./vite.config")).default;
}

test("serves on the development ports by default", async () => {
  vi.stubEnv("WEB_PORT", "");
  vi.stubEnv("GAME_SERVER_URL", "");
  vi.stubEnv("WEB_CACHE_DIR", "");
  const config = await loadConfig();
  expect(config.cacheDir).toBeUndefined();
  expect(config.server).toMatchObject({
    port: 5173,
    strictPort: true,
    proxy: {
      "/api": "http://127.0.0.1:8080",
      "/ws": { target: "http://127.0.0.1:8080", ws: true },
    },
  });
});

test("takes its settings from the environment", async () => {
  vi.stubEnv("WEB_PORT", "6000");
  vi.stubEnv("GAME_SERVER_URL", "http://127.0.0.1:6001");
  vi.stubEnv("WEB_CACHE_DIR", "somewhere/else");
  const config = await loadConfig();
  expect(config.cacheDir).toBe("somewhere/else");
  expect(config.server).toMatchObject({
    port: 6000,
    proxy: {
      "/api": "http://127.0.0.1:6001",
      "/ws": { target: "http://127.0.0.1:6001", ws: true },
    },
  });
});

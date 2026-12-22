import { randomInt } from "node:crypto";
import { createServer } from "node:net";
import { defineConfig, devices } from "@playwright/test";

// Every run gets free ports, so it can run beside `make dev` and beside other
// runs. Playwright loads this file again in each worker process. Those inherit
// the environment, so they see the ports that the first load chose.
const serverPort = await stablePort("E2E_SERVER_PORT", 20_000);
const devPort = await stablePort("E2E_DEV_PORT", 23_000);
const previewPort = await stablePort("E2E_PREVIEW_PORT", 26_000);

const gameServer = `http://127.0.0.1:${serverPort}`;
const devClient = `http://127.0.0.1:${devPort}`;
const previewClient = `http://127.0.0.1:${previewPort}`;

// Vite refuses to start twice with one cache directory, so do not share `make dev`'s.
const clientEnv = { GAME_SERVER_URL: gameServer, WEB_CACHE_DIR: "node_modules/.vite-e2e" };

const isCI = Boolean(process.env.CI);

export default defineConfig({
  testDir: ".",
  fullyParallel: true,
  forbidOnly: isCI,
  reporter: [["list"], ["html", { open: "never" }]],
  use: { trace: "retain-on-failure", screenshot: "only-on-failure" },
  metadata: { gameServer },
  projects: [
    // The development build is the only one where StrictMode mounts everything twice.
    { name: "development", use: { ...devices["Desktop Chrome"], baseURL: devClient } },
    // The files that players download.
    { name: "production", use: { ...devices["Desktop Chrome"], baseURL: previewClient } },
  ],
  // Playwright stops only the processes it started. `make test-e2e` builds both programs first.
  webServer: [
    {
      name: "server",
      command: "./gameserver",
      cwd: "../../server/bin",
      url: `${gameServer}/healthz`,
      env: {
        HTTP_ADDR: `127.0.0.1:${serverPort}`,
        METRICS_ADDR: "127.0.0.1:0",
        CONTENT_DIR: "../../content",
        // No test needs a database yet. Never fall back to the developer's.
        DATABASE_URL: "postgres://e2e@127.0.0.1:1/none",
      },
      gracefulShutdown: { signal: "SIGTERM", timeout: 5_000 },
      reuseExistingServer: false,
    },
    {
      name: "development client",
      command: "node_modules/.bin/vite --host 127.0.0.1",
      cwd: "../../web",
      url: devClient,
      env: { ...clientEnv, WEB_PORT: devPort },
      reuseExistingServer: false,
    },
    {
      name: "production client",
      command: `node_modules/.bin/vite preview --host 127.0.0.1 --strictPort --port ${previewPort}`,
      cwd: "../../web",
      url: previewClient,
      env: clientEnv,
      reuseExistingServer: false,
    },
  ],
});

async function stablePort(variable: string, rangeStart: number): Promise<string> {
  const port = process.env[variable] || String(await freePort(rangeStart));
  process.env[variable] = port;
  return port;
}

// Asking the system for a free port is not enough: it hands out the same range to
// outgoing connections, which can take the port before the program starts. Linux
// and macOS both leave 20000 to 29999 alone.
async function freePort(rangeStart: number): Promise<number> {
  for (let attempt = 0; attempt < 20; attempt++) {
    const port = rangeStart + randomInt(3_000);
    if (await isFree(port)) {
      return port;
    }
  }
  throw new Error(`no free port from ${rangeStart}`);
}

function isFree(port: number): Promise<boolean> {
  return new Promise((resolve) => {
    const probe = createServer();
    probe.once("error", () => resolve(false));
    probe.listen(port, "127.0.0.1", () => probe.close(() => resolve(true)));
  });
}

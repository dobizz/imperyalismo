import { randomBytes, randomInt } from "node:crypto";
import { createServer } from "node:net";
import { defineConfig, devices } from "@playwright/test";

// Every run gets free ports, so it can run beside `make dev` and beside other
// runs. Playwright loads this file again in each worker process. Those inherit
// the environment, so they see the ports that the first load chose.
const devServerPort = await stablePort("E2E_DEV_SERVER_PORT", 20_000);
const previewServerPort = await stablePort("E2E_PREVIEW_SERVER_PORT", 20_000);
const devPort = await stablePort("E2E_DEV_PORT", 23_000);
const previewPort = await stablePort("E2E_PREVIEW_PORT", 26_000);

const devClient = `http://127.0.0.1:${devPort}`;
const previewClient = `http://127.0.0.1:${previewPort}`;

// The game trusts one public address, so each client gets a game server of its own. Each also gets
// a database of its own, so both can test the same players at the same time.
const databaseServer =
  process.env.TEST_DATABASE_URL ||
  "postgres://imperyalismo:imperyalismo@127.0.0.1:5432/postgres?sslmode=disable";
process.env.E2E_RUN ||= randomBytes(8).toString("hex");
const devDatabase = databaseURL("dev");
const previewDatabase = databaseURL("preview");
// Read by database.ts.
process.env.E2E_DATABASE_URLS = JSON.stringify([devDatabase, previewDatabase]);

// Vite refuses to start twice with one cache directory, so do not share `make dev`'s.
const cache = { WEB_CACHE_DIR: "node_modules/.vite-e2e" };

const isCI = Boolean(process.env.CI);

export default defineConfig({
  testDir: ".",
  globalSetup: "./database.ts",
  fullyParallel: true,
  forbidOnly: isCI,
  reporter: [["list"], ["html", { open: "never" }]],
  use: { trace: "retain-on-failure", screenshot: "only-on-failure" },
  projects: [
    // The development build is the only one where StrictMode mounts everything twice.
    { name: "development", use: { ...devices["Desktop Chrome"], baseURL: devClient } },
    // The files that players download.
    { name: "production", use: { ...devices["Desktop Chrome"], baseURL: previewClient } },
  ],
  // Playwright stops only the processes it started. `make test-e2e` builds both programs first.
  webServer: [
    gameServer("development server", devServerPort, devClient, devDatabase),
    gameServer("production server", previewServerPort, previewClient, previewDatabase),
    {
      name: "development client",
      command: "node_modules/.bin/vite --host 127.0.0.1",
      cwd: "../../web",
      url: devClient,
      env: { ...cache, WEB_PORT: devPort, GAME_SERVER_URL: `http://127.0.0.1:${devServerPort}` },
      reuseExistingServer: false,
    },
    {
      name: "production client",
      command: `node_modules/.bin/vite preview --host 127.0.0.1 --strictPort --port ${previewPort}`,
      cwd: "../../web",
      url: previewClient,
      env: { ...cache, GAME_SERVER_URL: `http://127.0.0.1:${previewServerPort}` },
      reuseExistingServer: false,
    },
  ],
});

function gameServer(name: string, port: string, publicURL: string, database: string) {
  return {
    name,
    command: "./gameserver",
    cwd: "../../server/bin",
    url: `http://127.0.0.1:${port}/healthz`,
    env: {
      HTTP_ADDR: `127.0.0.1:${port}`,
      METRICS_ADDR: "127.0.0.1:0",
      CONTENT_DIR: "../../content",
      DATABASE_URL: database,
      PUBLIC_URL: publicURL,
      // The Go tests use the same variable.
      OIDC_ISSUER: process.env.TEST_OIDC_ISSUER || "http://localhost:8081/realms/imperyalismo",
      OIDC_CLIENT_ID: "imperyalismo-server",
      OIDC_CLIENT_SECRET: "local-dev-only",
    },
    gracefulShutdown: { signal: "SIGTERM" as const, timeout: 5_000 },
    reuseExistingServer: false,
  };
}

// The database does not exist yet: the server connects only when it needs to, and database.ts
// creates it before the first test. Never use the developer's own.
function databaseURL(client: string): string {
  const url = new URL(databaseServer);
  url.pathname = `/imperyalismo_e2e_${process.env.E2E_RUN}_${client}`;
  return url.href;
}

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

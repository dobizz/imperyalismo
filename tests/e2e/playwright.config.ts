import { randomInt } from "node:crypto";
import { createServer } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { defineConfig, devices } from "@playwright/test";

// The guard of a run removes its servers, databases and files, also after kill -9. See ../README.md.
const run = process.env.IMPERYALISMO_TEST_RUN;
if (!run) {
  throw new Error(
    "Nothing would clean up after this run. Start the browser tests with `make test-e2e`.",
  );
}

// Every run gets free ports, so it can run beside `make dev` and beside other
// runs. Playwright loads this file again in each worker process. Those inherit
// the environment, so they see the ports that the first load chose.
const devServerPort = await stablePort("E2E_DEV_SERVER_PORT", 20_000);
const previewServerPort = await stablePort("E2E_PREVIEW_SERVER_PORT", 20_000);
const economyServerPort = await stablePort("E2E_ECONOMY_SERVER_PORT", 20_000);
const moderationServerPort = await stablePort("E2E_MODERATION_SERVER_PORT", 20_000);
const storeServerPort = await stablePort("E2E_STORE_SERVER_PORT", 20_000);
const tutorialServerPort = await stablePort("E2E_TUTORIAL_SERVER_PORT", 20_000);
const cashierPort = await stablePort("E2E_CASHIER_PORT", 20_000);
const devPort = await stablePort("E2E_DEV_PORT", 23_000);
const previewPort = await stablePort("E2E_PREVIEW_PORT", 26_000);
const economyPort = await stablePort("E2E_ECONOMY_PORT", 26_000);

const moderationPort = await stablePort("E2E_MODERATION_PORT", 26_000);
const storePort = await stablePort("E2E_STORE_PORT", 26_000);
const tutorialPort = await stablePort("E2E_TUTORIAL_PORT", 26_000);

const devClient = `http://127.0.0.1:${devPort}`;
const previewClient = `http://127.0.0.1:${previewPort}`;
const economyClient = `http://127.0.0.1:${economyPort}`;
const moderationClient = `http://127.0.0.1:${moderationPort}`;
const storeClient = `http://127.0.0.1:${storePort}`;
const tutorialClient = `http://127.0.0.1:${tutorialPort}`;

// The game trusts one public address, so each client gets a game server of its own. Each also gets
// a database of its own, so both can test the same players at the same time.
const databaseServer =
  process.env.TEST_DATABASE_URL ||
  "postgres://imperyalismo:imperyalismo@127.0.0.1:5433/postgres?sslmode=disable";
const devDatabase = databaseURL("dev");
const previewDatabase = databaseURL("preview");
const economyDatabase = databaseURL("economy");
const moderationDatabase = databaseURL("moderation");
const storeDatabase = databaseURL("store");
const tutorialDatabase = databaseURL("tutorial");
// Read by database.ts and players.ts.
process.env.E2E_DATABASE_URLS = JSON.stringify([
  devDatabase,
  previewDatabase,
  moderationDatabase,
  storeDatabase,
  tutorialDatabase,
  economyDatabase,
]);

// Building takes long in the real game, so some tests have a server with other game data. Every run has a
// directory of its own for temporary files.
const quickContent = join(tmpdir(), "quick-content");

// Vite refuses to start twice with one cache directory, so do not share `make dev`'s. That goes for the
// previews as well.
const cache = { WEB_CACHE_DIR: "node_modules/.vite-e2e" };
const economyCache = { WEB_CACHE_DIR: "node_modules/.vite-e2e-economy" };
const moderationCache = { WEB_CACHE_DIR: "node_modules/.vite-e2e-moderation" };
const storeCache = { WEB_CACHE_DIR: "node_modules/.vite-e2e-store" };
const tutorialCache = { WEB_CACHE_DIR: "node_modules/.vite-e2e-tutorial" };

const isCI = Boolean(process.env.CI);
/** The tests that need the game data of quickContent.ts. */
const QUICK = [
  "diplomacy.spec.ts",
  "economy.spec.ts",
  "elimination.spec.ts",
  "governance.spec.ts",
  "history.spec.ts",
  "knowledge.spec.ts",
  "leaving.spec.ts",
  "market.spec.ts",
  "movement.spec.ts",
  "names.spec.ts",
  "results.spec.ts",
  "siege.spec.ts",
];

/** Suspends a player and makes another one a moderator, which would disturb every other test of the two. */
const MODERATION = "moderation.spec.ts";
/** Buys things from a made-up payment company, on the only server that knows one. */
const STORE = "store.spec.ts";
/** Needs players who have never been in a match, and the real game data. */
const TUTORIAL = "tutorial.spec.ts";
/** Starts a match, which takes a seat for good. On the server of the tutorial alice has seats left. */
const KEYBOARD_MATCH = "keyboardMatch.spec.ts";
/** Lets agents play, on the server of the moderators, the only one where that is switched on. One server fewer to start. */
const AGENTS = "agents.spec.ts";
const OWN_SERVER = [...QUICK, MODERATION, STORE, TUTORIAL, KEYBOARD_MATCH, AGENTS];

export default defineConfig({
  testDir: ".",
  globalSetup: "./database.ts",
  fullyParallel: true,
  // Longer than a start may take, see ready.ts, so that a start that hangs is reported as one.
  timeout: 90_000,
  forbidOnly: isCI,
  reporter: [["list"], ["html", { open: "never" }]],
  use: { trace: "retain-on-failure", screenshot: "only-on-failure" },
  projects: [
    // The development build is the only one where StrictMode mounts everything twice.
    {
      name: "development",
      testIgnore: OWN_SERVER,
      use: { ...devices["Desktop Chrome"], baseURL: devClient },
    },
    // The files that players download.
    {
      name: "production",
      testIgnore: OWN_SERVER,
      use: { ...devices["Desktop Chrome"], baseURL: previewClient },
    },
    // The same files, with quicker construction, marching and sieges, and few matches per player.
    {
      name: "economy",
      testMatch: QUICK,
      use: { ...devices["Desktop Chrome"], baseURL: economyClient },
    },
    {
      name: "moderation",
      testMatch: MODERATION,
      use: { ...devices["Desktop Chrome"], baseURL: moderationClient },
    },
    {
      name: "store",
      testMatch: STORE,
      use: { ...devices["Desktop Chrome"], baseURL: storeClient },
    },
    {
      name: "tutorial",
      testMatch: [TUTORIAL, KEYBOARD_MATCH],
      use: { ...devices["Desktop Chrome"], baseURL: tutorialClient },
    },
    {
      name: "agents",
      testMatch: AGENTS,
      // It needs alice, who is suspended for a while over there.
      dependencies: ["moderation"],
      use: { ...devices["Desktop Chrome"], baseURL: moderationClient },
    },
  ],
  // Playwright stops only the processes it started. `make test-e2e` builds both programs first.
  webServer: [
    gameServer("development server", devServerPort, devClient, devDatabase),
    gameServer("production server", previewServerPort, previewClient, previewDatabase),
    {
      ...gameServer(
        "economy server",
        economyServerPort,
        economyClient,
        economyDatabase,
        quickContent,
      ),
      command: `node ../../tests/e2e/quickContent.ts "${quickContent}" && exec ./gameserver`,
    },
    withAgents(
      gameServer("moderation server", moderationServerPort, moderationClient, moderationDatabase),
    ),
    withCashier(gameServer("store server", storeServerPort, storeClient, storeDatabase)),
    gameServer("tutorial server", tutorialServerPort, tutorialClient, tutorialDatabase),
    {
      name: "development client",
      command: "node_modules/.bin/vite --host 127.0.0.1",
      cwd: "../../web",
      url: devClient,
      env: { ...cache, WEB_PORT: devPort, GAME_SERVER_URL: `http://127.0.0.1:${devServerPort}` },
      reuseExistingServer: false,
    },
    preview("production client", previewPort, previewClient, previewServerPort),
    {
      ...preview("economy client", economyPort, economyClient, economyServerPort),
      env: { ...economyCache, GAME_SERVER_URL: `http://127.0.0.1:${economyServerPort}` },
    },
    {
      ...preview("moderation client", moderationPort, moderationClient, moderationServerPort),
      env: { ...moderationCache, GAME_SERVER_URL: `http://127.0.0.1:${moderationServerPort}` },
    },
    {
      ...preview("store client", storePort, storeClient, storeServerPort),
      env: { ...storeCache, GAME_SERVER_URL: `http://127.0.0.1:${storeServerPort}` },
    },
    {
      ...preview("tutorial client", tutorialPort, tutorialClient, tutorialServerPort),
      env: { ...tutorialCache, GAME_SERVER_URL: `http://127.0.0.1:${tutorialServerPort}` },
    },
  ],
});

/** The same server, built with a payment company that takes no money and has an address of its own. */
function withCashier(server: ReturnType<typeof gameServer>) {
  return {
    ...server,
    command: "./gameserver-e2e",
    env: {
      ...server.env,
      E2E_CASHIER_ADDR: `127.0.0.1:${cashierPort}`,
      BILLING_CATALOGUE: "../../tests/e2e/storeCatalogue.json",
    },
  };
}

/** The same server with the address for agents. No test signs an agent in here. `make agents` does. */
function withAgents(server: ReturnType<typeof gameServer>) {
  const address = `http://127.0.0.1:${moderationServerPort}/mcp`;
  return { ...server, env: { ...server.env, MCP_URL: address } };
}

/** Serves the files that players download. */
function preview(name: string, port: string, url: string, serverPort: string) {
  return {
    name,
    command: `node_modules/.bin/vite preview --host 127.0.0.1 --strictPort --port ${port}`,
    cwd: "../../web",
    url,
    env: { ...cache, GAME_SERVER_URL: `http://127.0.0.1:${serverPort}` },
    reuseExistingServer: false,
  };
}

function gameServer(
  name: string,
  port: string,
  publicURL: string,
  database: string,
  content = "../../content",
) {
  return {
    name,
    command: "./gameserver",
    cwd: "../../server/bin",
    url: `http://127.0.0.1:${port}/healthz`,
    env: {
      HTTP_ADDR: `127.0.0.1:${port}`,
      METRICS_ADDR: "127.0.0.1:0",
      CONTENT_DIR: content,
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
  url.pathname = `/${run}_${client}`;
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

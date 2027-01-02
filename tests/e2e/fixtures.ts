import { test as base, expect, type Page } from "@playwright/test";
import { screenReady } from "./ready";

export { expect };

// A match counts as running a moment before the server takes sockets for it. The client tries again.
const EARLY_SOCKET = /WebSocket connection to '.*\/ws\/matches\/.*Unexpected response code: 503/;

/** Collects everything the page reports as an error, from now on. */
export function collectErrors(page: Page): string[] {
  const errors: string[] = [];
  page.on("console", (message) => {
    if (message.type() === "error" && !EARLY_SOCKET.test(message.text())) {
      errors.push(`console: ${message.text()} (${message.location().url})`);
    }
  });
  page.on("pageerror", (error) => errors.push(`uncaught: ${error.stack ?? error.message}`));
  return errors;
}

/** Use this instead of Playwright's own `test`: it fails a test whose page reports an error. */
export const test = base.extend<{ failOnPageErrors: undefined }>({
  failOnPageErrors: [
    async ({ page }, use) => {
      const errors = collectErrors(page);
      await use(undefined);
      expect(errors, "the page reported errors").toEqual([]);
    },
    { auto: true },
  ],
});

/** Signs in with a user of the local Keycloak. Starts at the current page and returns there. */
export async function signIn(page: Page, username: "alice" | "bob" | "carol") {
  await page.getByRole("link", { name: "Other ways to sign in" }).click();
  await page.getByLabel("Username or email").fill(username);
  await page.getByLabel("Password", { exact: true }).fill("password");
  await page.getByRole("button", { name: "Sign In" }).click();
  await screenReady(page.getByRole("button", { name: "Sign out" }), "the button to sign out");
}

/** Gives a player a name, unless an earlier test on the same database has done so. */
export async function chooseName(page: Page, name: string) {
  const nav = page.getByRole("navigation");
  await screenReady(nav, "the navigation");
  if (await nav.getByText("New player").isVisible()) {
    await page.getByLabel("Name", { exact: true }).fill(name);
    await page.getByRole("button", { name: "Save name" }).click();
    await expect(nav.getByText(name)).toBeVisible();
  }
}

export interface Nation {
  key: string;
  name: string;
}

/** The nations that a player can have, the longest name first. It takes the most room of all. For a signed-in player. */
export async function nationsByLength(page: Page): Promise<[Nation, ...Nation[]]> {
  const response = await page.request.get("/api/nations");
  expect(response.ok()).toBe(true);
  const { nations } = await response.json();
  return nations.sort((a: Nation, b: Nation) => b.name.length - a.name.length);
}

/** The tick in the match bar, live or last seen. */
export async function tick(page: Page): Promise<number> {
  const text = await page
    .locator(".match-bar")
    .getByText(/tick \d+$/i)
    .innerText();
  return Number(/\d+$/.exec(text)?.[0]);
}

/**
 * Waits until another minute of the match begins, which has 300 ticks. Much of the game moves only then. So
 * what a player orders right after this stays as it is for a whole minute, however late the test came here.
 */
export async function nextMinute(page: Page) {
  const minute = async () => Math.floor((await tick(page)) / 300);
  const now = await minute();
  await expect.poll(minute, { timeout: 90_000, intervals: [200] }).toBeGreaterThan(now);
}

/**
 * Makes the button of a provider name one that Keycloak does not have. The local Keycloak may have the
 * real one set up, and a test must not send anything to it.
 */
export async function withoutProvider(page: Page, provider: string) {
  await page.route(
    (url) => url.pathname === "/api/auth/login" && url.searchParams.get("provider") === provider,
    async (route) => {
      const response = await route.fetch({ maxRedirects: 0 });
      const target = new URL(response.headers().location ?? "");
      expect(target.searchParams.get("kc_idp_hint")).toBe(provider);
      target.searchParams.set("kc_idp_hint", "not-set-up");
      await route.fulfill({ response, headers: { ...response.headers(), location: target.href } });
    },
  );
}

/**
 * Where the match bar and the open panel are, both in one frame as the browser paints it. measureBar.ts moves the panel after
 * the bar has changed and before that is seen, so a test that looks in between, or at one after the other, sees what no player
 * does. An observer that begins later is told later, so this one looks after that.
 */
export async function paintedBoxes(page: Page): Promise<{ bar: DOMRect; panel: DOMRect }> {
  const [bar, panel] = await page.locator(".match-bar").evaluate(
    (element) =>
      new Promise<(DOMRect | undefined)[]>((resolve) => {
        const observer = new ResizeObserver(() => {
          observer.disconnect();
          const boxes = [element, document.querySelector(".panel")];
          resolve(boxes.map((box) => box?.getBoundingClientRect().toJSON()));
        });
        observer.observe(element);
      }),
  );
  if (!bar || !panel) {
    throw new Error("there is no bar or no panel");
  }
  return { bar, panel };
}

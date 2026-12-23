import type { Browser, Page, WebSocketRoute } from "@playwright/test";
import { chooseName, collectErrors, expect, signIn, test } from "./fixtures";

const phone = { width: 390, height: 844 };

/** Opens a second browser for another player. Only refusals by the API may appear as errors. */
async function secondBrowser(browser: Browser, baseURL: string | undefined) {
  const context = await browser.newContext({ baseURL, viewport: phone });
  const page = await context.newPage();
  const errors = collectErrors(page);
  return {
    page,
    async close() {
      await context.close();
      expect(errors.filter((text) => !/status of 40[349].*\/api\/matches/.test(text))).toEqual([]);
    },
  };
}

const heading = (page: Page, name: string) => page.getByRole("heading", { name, exact: true });
const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true });

async function expectNoSidewaysScroll(page: Page) {
  const extra = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  expect(extra).toBe(0);
}

/**
 * Stands between a page and its game socket, so that a test can cut the connection. The socket goes
 * to the real server. Call it before the page opens one.
 */
async function cuttableSocket(page: Page) {
  const made: { page: WebSocketRoute; server: WebSocketRoute }[] = [];
  let down = false;
  const cut = (socket: WebSocketRoute) => socket.close({ code: 1001, reason: "cut by the test" });
  await page.routeWebSocket(/\/ws\/matches\//, async (socket) => {
    if (down) {
      await cut(socket);
    } else {
      made.push({ page: socket, server: socket.connectToServer() });
    }
  });
  return {
    /** How often the page reached the server. */
    count: () => made.length,
    async cut() {
      down = true;
      for (const socket of made) {
        await Promise.all([cut(socket.page), cut(socket.server)]);
      }
    },
    restore() {
      down = false;
    },
  };
}

const connection = (page: Page) => page.locator(".match-bar").getByRole("status");

/** The tick in the match bar, live or last seen. */
async function tick(page: Page): Promise<number> {
  const text = await page
    .locator(".match-bar")
    .getByText(/tick \d+$/i)
    .innerText();
  return Number(/\d+$/.exec(text)?.[0]);
}

/** Waits for a live connection on which time passes. */
async function expectLive(page: Page, after = 0) {
  await expect(connection(page)).toHaveText("Live", { timeout: 20_000 });
  const first = Math.max(after, await tick(page));
  await expect.poll(() => tick(page), { timeout: 10_000 }).toBeGreaterThan(first);
}

/** Creates a match with the keyboard only, starting on the page with the form. */
async function create(page: Page, name: string, isPrivate: boolean) {
  await page.getByLabel("Name of the match").focus();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.type(name);
  await page.keyboard.press("Tab"); // Length
  await page.keyboard.press("Tab"); // Seats
  await page.keyboard.press("Tab"); // Who can join
  if (isPrivate) {
    await page.keyboard.press("ArrowDown");
  }
  await page.keyboard.press("Tab");
  await expect(page.getByLabel("Easy")).toBeFocused();
  await button(page, "Create match").focus();
  await page.keyboard.press("Enter");
  await expect(heading(page, name)).toBeFocused();
}

// A started match counts towards the limit of its players for good. With the test below, alice and
// bob reach the limit of 2, so another test that needs a match needs other players.
test("two players in two browsers start a match with different nations and see it live", async ({
  page: alice,
  browser,
  baseURL,
}, testInfo) => {
  test.setTimeout(90_000);
  const socket = await cuttableSocket(alice);
  await alice.goto("/lobby/new");
  await signIn(alice, "alice");
  await chooseName(alice, "Lapulapu");
  await create(alice, "Private game", true);
  const link = await alice.getByLabel("Invite link").inputValue();

  // Bob gets the link before he has signed in on this browser.
  const second = await secondBrowser(browser, baseURL);
  const bob = second.page;
  await bob.goto(link);
  await signIn(bob, "bob");
  await chooseName(bob, "Humabon");
  await expect(heading(bob, "You are invited to a match")).toBeVisible();
  await button(bob, "Join this match").click();
  await expect(heading(bob, "Private game")).toBeVisible();
  await expect(alice.getByRole("status").getByText("Humabon joined.")).toBeVisible();

  await bob.getByLabel("Nation", { exact: true }).selectOption({ index: 1 });
  await button(bob, "Reserve").click();
  await expect(bob.getByText(/premium feature, which your account does not have/)).toBeVisible();
  await expectNoSidewaysScroll(bob);
  await alice.screenshot({ path: testInfo.outputPath("match-desktop.png"), fullPage: true });
  await bob.screenshot({ path: testInfo.outputPath("match-phone.png"), fullPage: true });

  await button(alice, "Start the match").click();
  const nations: string[] = [];
  for (const player of [alice, bob]) {
    await expect(player).toHaveURL(/\/match\/[0-9a-f-]{36}$/);
    await expect(player.locator("canvas")).toHaveCount(1);
    nations.push(await player.getByText(/^You play /).innerText());
  }
  expect(nations[0]).not.toBe(nations[1]);
  await expect(bob.getByLabel("Minimap")).toBeVisible({ timeout: 15_000 });
  await bob.screenshot({ path: testInfo.outputPath("map-phone.png") });

  // Both watch the match live. One loses the connection, and gets it back without a reload.
  await expectLive(bob);
  await expectLive(alice);
  expect(socket.count()).toBe(1);
  await alice.screenshot({ path: testInfo.outputPath("live-desktop.png") });
  await socket.cut();
  await expect(connection(alice)).toHaveText("Connection lost. Reconnecting…");
  const lost = await tick(alice);
  await expect(alice.locator(".match-bar")).toContainText(`Last seen at tick ${lost}`);
  await alice.screenshot({ path: testInfo.outputPath("lost-desktop.png") });
  socket.restore();
  await expectLive(alice, lost);
  expect(socket.count()).toBe(2);

  // Both also see the same result on the page of the match.
  await bob.getByRole("link", { name: "Players" }).click();
  await expect(bob.getByText("This match has started.")).toBeVisible();
  await expect(bob.getByRole("listitem").filter({ hasText: "Humabon (you)" })).toContainText(
    (nations[1] ?? "").replace("You play ", ""),
  );
  await second.close();
});

test("a public match is found, joined, left and cancelled", async ({
  page: alice,
  browser,
  baseURL,
}, testInfo) => {
  test.setTimeout(60_000);
  await alice.goto("/lobby/new");
  await signIn(alice, "alice");
  await chooseName(alice, "Lapulapu");
  await create(alice, "Public game", false);

  const second = await secondBrowser(browser, baseURL);
  const bob = second.page;
  await bob.goto("/");
  await signIn(bob, "bob");
  await chooseName(bob, "Humabon");
  await expect(button(bob, "Join Public game")).toBeVisible();
  await expectNoSidewaysScroll(bob);
  await bob.screenshot({ path: testInfo.outputPath("list-phone.png"), fullPage: true });
  await button(bob, "Join Public game").click();
  await expect(alice.getByRole("status").getByText("Humabon joined.")).toBeVisible();
  await button(bob, "Leave the match").click();
  await expect(heading(bob, "Matches")).toBeVisible();
  await expect(alice.getByRole("status").getByText("Humabon left.")).toBeVisible();

  await button(bob, "Join Public game").click();
  await expect(button(bob, "Leave the match")).toBeVisible();
  await button(alice, "Cancel the match…").click();
  await button(alice, "Cancel it for everyone").click();
  await expect(heading(alice, "Matches")).toBeVisible();
  await expect(alice.getByText("Public game")).toHaveCount(0);
  await alice.screenshot({ path: testInfo.outputPath("list-desktop.png"), fullPage: true });
  await expect(bob.getByText("This match was cancelled.")).toBeVisible();
  await second.close();
});

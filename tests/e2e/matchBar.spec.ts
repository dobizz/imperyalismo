import type { Page } from "@playwright/test";
import { expect, nationsByLength, paintedBoxes, signIn, test } from "./fixtures";
import { ID, playServer, snapshot } from "./playServer";
import { calmLoadedMap } from "./tour";

// A panel begins where the match bar ends, however high the bar is. How high depends on the names in it, on the counts
// in its buttons, on the width of the screen and on the size of the text.

test.describe.configure({ timeout: 120_000 });

const PANELS = ["Economy", "Market", "Diplomacy", "Standing orders", "Knowledge", "History"];

/** The nation with the longest name and as many questions as fill two digits, so that the bar is as long as it gets. */
async function openLongBar(page: Page) {
  await page.goto("/");
  await signIn(page, "alice");
  const nations = await nationsByLength(page);
  const [{ key: nation, name }] = nations;
  const questions = Array.from({ length: 12 }, (_, i) => ({
    ...{ event: `event_${i}`, choices: ["wait"], defaultChoice: "wait", deadlineTick: 9_000 },
  }));
  // Each part of a view brings the button of its panel.
  const parts = {
    ...{ economy: { finances: {} }, market: {}, technology: {}, espionage: {}, standingOrders: {} },
    ...{ relations: nations.map(({ key }) => ({ nation: key })), historicalEvents: { questions } },
  };
  const view = () => snapshot({ nation, ...parts });
  const server = await playServer(page, view, { nation, nations });
  await page.goto(`/match/${ID}`);
  await expect(page.locator(".match-bar")).toContainText(`You play ${name}`);
  await expect(page.locator(".match-bar")).toContainText("History (12)");
  await expect(page.getByText("Loading the map…")).toHaveCount(0);
  await calmLoadedMap(page);
  return server;
}

/** What cannot be clicked in the bar, although it was scrolled to. Empty is good. */
const unreachable = (page: Page) =>
  page.locator(".match-bar").evaluate((bar) =>
    // Not what is in a panel, which is a child of the bar in the page and beside it on the screen.
    [...bar.querySelectorAll(":scope > :is(a, button, details)")]
      .filter((control) => {
        control.scrollIntoView({ block: "nearest" });
        const { left, right, top, bottom } = control.getBoundingClientRect();
        return [
          [left + 4, top + 4],
          [right - 4, bottom - 4],
          [(left + right) / 2, (top + bottom) / 2],
        ].some(([x = 0, y = 0]) => !control.contains(document.elementFromPoint(x, y)));
      })
      .map((control) => control.textContent),
  );

/** The panel leaves the bar alone, and has a good part of the screen itself. */
async function expectPanelBelowBar(page: Page) {
  const { bar, panel } = await paintedBoxes(page);
  const height = page.viewportSize()?.height ?? 0;
  expect(panel.top).toBeGreaterThanOrEqual(bar.bottom);
  expect(panel.bottom).toBeCloseTo(height, 0);
  expect(panel.height).toBeGreaterThan(height / 2);
  expect(await unreachable(page)).toEqual([]);
}

// The first is the smallest, where the bar has to scroll. The wide ones are low, because each pixel of the map costs time
// without a graphics card.
for (const [width, height] of [
  [320, 568],
  [390, 844],
  [844, 390],
  [1024, 600],
  [1280, 600],
  [1920, 500],
] as const) {
  test(`no panel covers the match bar with the longest name at ${width} x ${height}`, async ({
    page,
  }, testInfo) => {
    test.skip(testInfo.project.name !== "production", "the same in both builds");
    // A small screen until the map is there, which takes long to draw without a graphics card.
    await page.setViewportSize({ width: 480, height: 300 });
    await openLongBar(page);
    await page.setViewportSize({ width, height });
    await page.screenshot({ path: testInfo.outputPath("closed.png") });
    expect(await unreachable(page)).toEqual([]);
    for (const name of PANELS) {
      await page
        .locator(".match-bar > button")
        .filter({ hasText: new RegExp(`^${name}`) })
        .click();
      await expect(page.locator(".panel").getByRole("heading", { name }).first()).toBeVisible();
      await expectPanelBelowBar(page);
    }
    await page.screenshot({ path: testInfo.outputPath("open.png") });

    await page.getByRole("button", { name: "Resign…" }).click();
    await expect(page.getByRole("alertdialog", { name: "Give up the match?" })).toBeVisible();
    await page.getByRole("button", { name: "Keep playing" }).click();
    // The map fills the screen behind both, whatever the bar takes of it.
    // It takes a new size with its next frame, which comes late here.
    await expect
      .poll(() => page.locator("canvas").first().boundingBox())
      .toEqual({ x: 0, y: 0, width, height });
  });
}

test("an open panel follows the match bar when that grows and shrinks", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 600 });
  await openLongBar(page);
  await page.getByRole("button", { name: "Economy" }).click();
  const height = async () => (await page.locator(".match-bar").boundingBox())?.height ?? 0;
  const before = await height();
  await page.locator(".match-bar").getByText("Volume").click();
  expect(await height()).toBeGreaterThan(before);
  await expectPanelBelowBar(page);
  await page.locator(".match-bar").getByText("Volume").click();
  expect(await height()).toBe(before);
  await expectPanelBelowBar(page);
  // Text of twice the size, as a player can choose in the browser.
  await page.addStyleTag({ content: "html { font-size: 200%; }" });
  expect(await height()).toBeGreaterThan(before);
  await expectPanelBelowBar(page);
});

test("an open panel follows the match bar when the connection is lost and comes back", async ({
  page,
}, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 600 });
  const server = await openLongBar(page);
  const bar = page.locator(".match-bar");
  const height = async () => (await bar.boundingBox())?.height ?? 0;
  await page.getByRole("button", { name: "Economy" }).click();
  await expectPanelBelowBar(page);
  const before = await height();
  // The bar says so in words that need another line, which puts its last buttons where the panel was.
  await server.disconnect();
  await expect(bar).toContainText("Connection lost. Reconnecting…");
  expect(await height()).toBeGreaterThan(before);
  await expectPanelBelowBar(page);
  await page.screenshot({ path: testInfo.outputPath("lost.png") });
  await server.reconnect();
  await expect(bar).toContainText("Live");
  expect(await height()).toBe(before);
  await expectPanelBelowBar(page);
});

import type { Locator, Page } from "@playwright/test";
import { HEX_WIDTH, hexCentre, shortWay } from "../../web/src/game/hex";
import { homeOf } from "../../web/src/game/home";
import { decodeMessage } from "../../web/src/game/testView";
import { MAP_COLUMNS } from "../../web/src/game/worldMap";
import { fromSnapshot, type View } from "../../web/src/net/view";
import { expect, test } from "./fixtures";
import { readColours } from "./pixels";
import { call, player } from "./players";

/** A busy machine draws a map slowly. */
const PATIENCE = 30_000;
/** The zoom at which a match starts. */
const ZOOM = 0.75;

const button = (page: Page, name: string) => page.getByRole("button", { name, exact: true });

/** Keeps the first view that the server sends, to know where things are on the screen. */
function firstView(page: Page) {
  const seen: { view?: View } = {};
  page.on("websocket", (socket) =>
    socket.on("framereceived", ({ payload }) => {
      const message = decodeMessage(payload as Buffer);
      if (message.case === "viewSnapshot") {
        seen.view = fromSnapshot(message.value);
      }
    }),
  );
  return seen;
}

/** The load of the nation and the loads of its provinces, as the page says them. */
async function loads(panel: Locator) {
  const summary = await panel.getByRole("region", { name: "Summary" }).innerText();
  const items = panel.getByRole("region", { name: "Load by province" }).getByRole("listitem");
  const each = (await items.allInnerTexts()).map((text) => Number(/load (\d+)/.exec(text)?.[1]));
  return {
    nation: Number(/(\d+) of a capacity of/.exec(summary)?.[1]),
    sum: each.reduce((sum, load) => sum + load, 0),
    provinces: each.length,
  };
}

async function expectNoSidewaysScroll(panel: Locator) {
  expect(await panel.evaluate((element) => element.scrollWidth - element.clientWidth)).toBe(0);
}

// Without a graphics card each pixel costs time.
test.use({ viewport: { width: 1024, height: 640 } });

test("a player sees the load by province, the overlay and an estimate", async ({
  page,
  baseURL: url,
}, testInfo) => {
  const baseURL = url ?? "";
  // Signing in, a match, a map and pictures of it: a slow machine needs long.
  test.setTimeout(4 * PATIENCE);
  const shot = (name: string) => page.screenshot({ path: testInfo.outputPath(`${name}.png`) });
  const seen = firstView(page);
  await player(page, "alice", "Lapulapu");
  const { id } = await call(page, baseURL, "post", "/api/matches", {
    name: "Governing",
    duration_days: 7,
    max_seats: 2,
    private: true,
    bots: ["easy"],
  });
  // A nation that starts with foreign towns in sight.
  await call(page, baseURL, "put", `/api/matches/${id}/nation`, { nation: "castile_and_aragon" });
  await call(page, baseURL, "post", `/api/matches/${id}/start`);
  await page.goto(`/match/${id}`);
  await button(page, "Economy").click({ timeout: PATIENCE });
  const panel = page.getByRole("region", { name: "Economy" });
  await button(page, "Governance").click();

  await expect(async () => {
    const { nation, sum, provinces } = await loads(panel);
    expect(provinces).toBeGreaterThan(1);
    expect(sum).toBe(nation);
  }).toPass({ timeout: PATIENCE });

  // A pixel of the hex of the player's home, east of its town and clear of the panel. The map starts there.
  await expect(page.getByLabel("Minimap")).toBeVisible({ timeout: PATIENCE });
  await expect.poll(() => seen.view, { timeout: PATIENCE }).toBeTruthy();
  const view = seen.view as View;
  const home = homeOf(view) as { col: number; row: number };
  const size = page.viewportSize() as { width: number; height: number };
  const onScreen = (col: number, row: number) => ({
    x: size.width / 2 + shortWay(hexCentre(home.col, home.row).x, hexCentre(col, row).x) * ZOOM,
    y: size.height / 2 + (hexCentre(col, row).y - hexCentre(home.col, home.row).y) * ZOOM,
  });
  const centre = onScreen(home.col, home.row);
  const point = { x: centre.x + 0.3 * HEX_WIDTH * ZOOM, y: centre.y };
  const colour = async () => (await readColours(page, [point]))[0] ?? [];
  const distance = (a: number[], b: number[]) =>
    a.reduce((sum, value, i) => sum + Math.abs(value - (b[i] ?? 0)), 0);
  const plain = await colour();
  await button(page, "Load").click();
  await expect
    .poll(async () => distance(await colour(), plain), { timeout: PATIENCE })
    .toBeGreaterThan(30);

  // A foreign province, the one whose town is nearest to home, chosen on the map.
  const foreign = [...view.towns]
    .map((index) => ({ col: index % MAP_COLUMNS, row: Math.floor(index / MAP_COLUMNS) }))
    .filter(({ col, row }) => view.hexes[row]?.[col]?.owner !== view.nation)
    .map((town) => ({ town, at: onScreen(town.col, town.row) }))
    // Clear of the match bar and the minimap.
    .filter(
      ({ at }) => at.x > 20 && at.x < size.width - 340 && at.y > 160 && at.y < size.height - 20,
    )
    .sort(
      (a, b) =>
        Math.hypot(a.at.x - centre.x, a.at.y - centre.y) -
        Math.hypot(b.at.x - centre.x, b.at.y - centre.y),
    )[0];
  const add = panel.getByRole("region", { name: "Add a province" });
  const select = add.getByLabel("Province to add");
  if (foreign) {
    await button(page, "Choose on the map").click();
    await expect(panel).toHaveCount(0);
    await page.mouse.click(foreign.at.x, foreign.at.y);
    await expect(select).not.toHaveValue("", { timeout: PATIENCE });
  } else {
    await select.selectOption({ index: 1 });
  }
  testInfo.annotations.push({ type: "chosen on the map", description: String(Boolean(foreign)) });
  const row = add.getByRole("table").getByRole("row", { name: /^Load/ });
  await expect(row).toBeVisible();
  const [now = 0, then = 0] = (await row.getByRole("cell").allInnerTexts()).map(Number);
  expect(then).toBeGreaterThan(now);

  // Pictures to look at: the desktop and a phone, light and dark, and the overlay near and far.
  await add.getByRole("table").scrollIntoViewIfNeeded();
  await shot("estimate-desktop");
  await page.emulateMedia({ colorScheme: "dark" });
  await panel.evaluate((element) => element.scrollTo(0, 0));
  await shot("summary-desktop-dark");
  await page.setViewportSize({ width: 390, height: 844 });
  await expectNoSidewaysScroll(panel);
  await add.getByRole("table").scrollIntoViewIfNeeded();
  await shot("estimate-phone-dark");
  await page.emulateMedia({ colorScheme: "light" });

  // The overlay stays when the panel closes, near and far.
  await button(page, "Close").click();
  await page.setViewportSize(size);
  await shot("overlay-near");
  await page.mouse.move(size.width / 2, size.height / 2);
  await page.mouse.wheel(0, 2500);
  await page.waitForTimeout(500);
  await shot("overlay-far");
});

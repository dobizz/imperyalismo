import type { Page } from "@playwright/test";
import {
  centreOn,
  limitView,
  type Size,
  seamCopy,
  type View,
  wheelFactor,
  zoomAt,
} from "../../web/src/game/camera";
import { HEX_WIDTH, hexCentre } from "../../web/src/game/hex";
import { MAP_COLUMNS, MAP_ROWS, TERRAIN_LETTERS } from "../../web/src/game/worldMap";
import { expect, test } from "./fixtures";
import { drawFrames, forgetFrames, frameCost, measureFrames } from "./frameCost";
import { colours, readColours, world } from "./pixels";
import { mapReady, screenReady } from "./ready";
import { calmMap } from "./tour";

// These tests compare the pixels on the screen with the map file instead of with stored images.
// Text and smooth edges differ between macOS and Linux, but the flat colour of a hex does not, and
// a wrong hex is reported by name.

// Without a graphics card each pixel costs time, so the screen is small. Playwright's own limit of
// 30 s would be tight on a busy machine.
const screen: Size = { width: 800, height: 450 };
test.use({ viewport: screen });
test.describe.configure({ timeout: 120_000 }); // A very busy computer draws only a few frames a second.
// Both builds draw the same. match.spec.ts covers starting and stopping in the development build.
test.beforeEach(() => {
  test.skip(test.info().project.name !== "production", "the same in both builds");
});

const START: View = { ...hexCentre(182, 46), zoom: 0.75 };
const MINIMAP: Size = { width: 300, height: 108 };

const minimap = (page: Page) => page.getByLabel("Minimap");

async function openMap(page: Page) {
  await page.goto("/match");
  await mapReady(page);
}

/** Clicks the minimap and returns the view that must follow. */
async function lookAt(page: Page, x: number, y: number, view: View): Promise<View> {
  await minimap(page).click({ position: { x, y } });
  return centreOn(view, { x: x / MINIMAP.width, y: y / MINIMAP.height }, screen);
}

async function wheel(page: Page, deltaY: number, view: View): Promise<View> {
  const pointer = { x: 300, y: 200 };
  await page.mouse.move(pointer.x, pointer.y);
  await page.mouse.wheel(0, deltaY);
  return zoomAt(view, wheelFactor(deltaY), pointer, screen);
}

function nearestTerrain(colour: number[]): number {
  const distances = colours.map((known) =>
    known.reduce((sum, value, i) => sum + (value - (colour[i] ?? 0)) ** 2, 0),
  );
  return distances.indexOf(Math.min(...distances));
}

/** Compares each hex on the screen with the map file. Returns the wrong ones and how many it saw. */
async function wrongHexes(page: Page, view: View, terrain = world.terrain) {
  const hexes: { name: string; expected: string; x: number; y: number }[] = [];
  const shifts = [0, seamCopy(view, screen)].filter((shift, i) => i === 0 || shift !== 0);
  for (let row = 0; row < MAP_ROWS; row++) {
    for (let col = 0; col < MAP_COLUMNS; col++) {
      const centre = hexCentre(col, row);
      for (const shift of shifts) {
        // Left of the middle, because marks and towns are in the middle.
        const x = (centre.x - 0.4 * HEX_WIDTH - view.x - shift) * view.zoom + screen.width / 2;
        const y = (centre.y - view.y) * view.zoom + screen.height / 2;
        const onScreen = x > 0 && x < screen.width && y > 0 && y < screen.height;
        // The minimap covers a corner.
        if (onScreen && !(x > screen.width - 316 && y > screen.height - 124)) {
          hexes.push({
            name: `row ${row}, column ${col}`,
            expected: terrain[row]?.[col] ?? "",
            x,
            y,
          });
        }
      }
    }
  }
  const seen = await readColours(page, hexes);
  const wrong = hexes.flatMap(({ name, expected }, i) => {
    const drawn = TERRAIN_LETTERS[nearestTerrain(seen[i] ?? [])];
    return drawn === expected ? [] : [`${name} is ${expected} but looks like ${drawn}`];
  });
  return { wrong, count: hexes.length };
}

/** Waits until the screen shows a view. Names of towns may cover a few hexes. */
async function expectHexes(page: Page, view: View, allowed = 0, terrain = world.terrain) {
  await expect(async () => {
    const { wrong, count } = await wrongHexes(page, view, terrain);
    expect(count).toBeGreaterThan(50);
    expect(wrong.length, wrong.slice(0, 5).join("\n")).toBeLessThanOrEqual(allowed * count);
  }).toPass({ timeout: 20_000 });
}

test("the start shows the real map", async ({ page }) => {
  await openMap(page);
  await expectHexes(page, START, 0.05);
});

test("the map continues across the wrap edge without a seam", async ({ page }) => {
  await openMap(page);
  // The far north, where Siberia and Alaska meet at the edge of the map.
  let view = await lookAt(page, 0, 14, START);
  view = await wheel(page, 250, view);
  expect(seamCopy(view, screen)).not.toBe(0);
  await expectHexes(page, view, 0.05);
  await test.info().attach("seam.png", { body: await page.screenshot(), contentType: "image/png" });

  // At sea the picture repeats with every hex, so the hexes at the seam must equal those beside it.
  view = await lookAt(page, 0, 50, view);
  await expectHexes(page, view);
  const seam = screen.width / 2;
  const step = HEX_WIDTH * view.zoom;
  const points: { x: number; y: number }[] = [];
  for (let y = 100; y < 320; y += 5) {
    for (let x = -step; x <= step; x += 1) {
      points.push({ x: seam + x, y }, { x: seam + x + 4 * step, y });
    }
  }
  const pixels = await readColours(page, points);
  let largest = 0;
  for (let i = 0; i < pixels.length; i += 2) {
    for (const channel of [0, 1, 2]) {
      const here = pixels[i]?.[channel] ?? 0;
      largest = Math.max(largest, Math.abs(here - (pixels[i + 1]?.[channel] ?? 0)));
    }
  }
  // Marks fall between pixels in a slightly different way. A gap would show the dark background.
  expect(largest).toBeLessThan(40);
});

test("drag, keys and wheel move the camera within its limits", async ({ page }) => {
  await openMap(page);
  let view = await wheel(page, -300, START);
  await expectHexes(page, view, 0.05);

  await page.mouse.move(400, 200);
  await page.mouse.down();
  await page.mouse.move(200, 150, { steps: 4 });
  await page.mouse.up();
  view = limitView({ ...view, x: view.x + 200 / view.zoom, y: view.y + 50 / view.zoom }, screen);
  await expectHexes(page, view, 0.05);

  const top = () =>
    page
      .getByTestId("minimap-view")
      .first()
      .evaluate((area) => Number.parseFloat(area.style.top));
  await page.keyboard.down("w");
  // A key moves the map by 50 ms at most in each frame, so a few frames a second make a long way of it.
  await expect
    .poll(top, { message: "the key moves the map to its top", timeout: 60_000 })
    .toBeCloseTo(0, 5);
  await page.keyboard.up("w");
  await calmMap(page);

  // As far out as possible, the whole height of the map fills the screen, and nothing more.
  for (let i = 0; i < 7; i++) {
    view = await wheel(page, 300, view);
  }
  const area = page.getByTestId("minimap-view").first();
  await expect
    .poll(() => area.evaluate(({ style }) => Number.parseFloat(style.height)))
    .toBeCloseTo(100, 3);
});

test("the far view shows the same map", async ({ page }) => {
  await openMap(page);
  let view = START;
  for (let i = 0; i < 7; i++) {
    view = await wheel(page, 300, view);
  }
  view = await lookAt(page, 0, 50, view);
  // Coasts of one hex are only five pixels wide here.
  await expectHexes(page, view, 0.05);
});

test("hexes that the player does not know look unknown", async ({ page }) => {
  const known = world.terrain.map((row, i) =>
    [...row].map((letter, col) => (i > 40 && col < 185 ? letter : "?")).join(""),
  );
  await page.route("**/assets/map/world.json", async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, json: { ...(await response.json()), terrain: known } });
  });
  await openMap(page);
  await expectHexes(page, START, 0.05, known);
});

test("a map that cannot load says so", async ({ browser, baseURL }) => {
  // A page of its own, because the shared one fails the test when the browser reports an error.
  const page = await browser.newPage({ baseURL });
  await page.route("**/assets/map/world.json", (route) => route.fulfill({ status: 500 }));
  await page.goto("/match");
  await screenReady(page.getByRole("alert"), "the message that there is no map");
  await page.close();
});

test("panning leaves most of each frame free", async ({ page }) => {
  await measureFrames(page);
  await openMap(page);
  await page.keyboard.down("d");
  await drawFrames(page, 20); // The first frames draw the names of towns.
  await forgetFrames(page);
  await drawFrames(page, 60);
  const { ratio, report, sent } = await frameCost(page);
  await page.keyboard.up("d");
  test.info().annotations.push({ type: "frame times", description: report });
  console.log(`[${test.info().project.name}] ${report}`);
  // Only our own work has a limit here: test machines have no graphics card, so the time between frames says how fast they
  // imitate one. It is 0.4 to 0.75, and up to 1.65 for the 3,000 moving units in fog.spec.ts.
  expect(ratio).toBeLessThan(1);
  // Only land that comes into view is built. It is 8 kB a frame, and 490 kB if all land in view is built anew each time,
  // which the time above does not always show.
  expect(sent).toBeLessThan(30_000);
});

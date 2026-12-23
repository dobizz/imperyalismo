import { readFileSync } from "node:fs";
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
import { MAP_COLUMNS, MAP_ROWS, TERRAIN_LETTERS, TERRAINS } from "../../web/src/game/worldMap";
import { expect, test } from "./fixtures";

// These tests compare the pixels on the screen with the map file instead of with stored images.
// Text and smooth edges differ between macOS and Linux, but the flat colour of a hex does not, and
// a wrong hex is reported by name.

const assets = new URL("../../web/public/assets/", import.meta.url);
const world: { terrain: string[] } = JSON.parse(
  readFileSync(new URL("map/world.json", assets), "utf8"),
);
// Without a graphics card each pixel costs time, so the screen is small. Playwright's own limit of
// 30 s would be tight on a busy machine.
const screen: Size = { width: 800, height: 450 };
test.use({ viewport: screen });
test.describe.configure({ timeout: 60_000 });
// Both builds draw the same. match.spec.ts covers starting and stopping in the development build.
test.beforeEach(() => {
  test.skip(test.info().project.name !== "production", "the same in both builds");
});

const START: View = { ...hexCentre(182, 46), zoom: 0.75 };
const MINIMAP: Size = { width: 300, height: 108 };

/** The flat colour of each terrain, from its tile. */
const colours = TERRAINS.map((terrain) => {
  const tile = readFileSync(new URL(`tiles/${terrain}.svg`, assets), "utf8");
  const [, hex = ""] = /<rect [^>]*fill="#(\w{6})"/.exec(tile) ?? [];
  return [0, 2, 4].map((at) => Number.parseInt(hex.slice(at, at + 2), 16));
});

const minimap = (page: Page) => page.getByLabel("Minimap");

async function openMap(page: Page) {
  await page.goto("/match");
  await expect(minimap(page)).toBeVisible();
  await expect(page.getByRole("status")).toHaveCount(0);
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

/** Reads the colours at some points of a real screenshot. */
async function readColours(page: Page, points: { x: number; y: number }[]): Promise<number[][]> {
  const png = (await page.screenshot()).toString("base64");
  return page.evaluate(
    async ({ png, points }) => {
      const blob = await (await fetch(`data:image/png;base64,${png}`)).blob();
      const image = await createImageBitmap(blob);
      // Not in the page, so it does not count as a second canvas of the game.
      const context = new OffscreenCanvas(image.width, image.height).getContext("2d");
      context?.drawImage(image, 0, 0);
      // All at once: reading single pixels takes seconds.
      const data = context?.getImageData(0, 0, image.width, image.height).data;
      return points.map(({ x, y }) => {
        const at = 4 * (Math.floor(y) * image.width + Math.floor(x));
        return [...(data?.slice(at, at + 3) ?? [])];
      });
    },
    { png, points },
  );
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
  await expect.poll(top, { timeout: 20_000 }).toBeCloseTo(0, 5);
  await page.keyboard.up("w");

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
  await expect(page.getByRole("alert")).toBeVisible();
  await page.close();
});

test("panning leaves most of each frame free", async ({ page }) => {
  await page.addInitScript(() => {
    const original = window.requestAnimationFrame.bind(window);
    window.frames60 = { work: [], times: [] };
    window.requestAnimationFrame = (callback) =>
      original((time) => {
        const start = performance.now();
        callback(time);
        window.frames60.work.push(performance.now() - start);
        window.frames60.times.push(time);
      });
  });
  await openMap(page);
  await page.keyboard.down("d");
  await page.waitForTimeout(1000); // The first frames draw the names of towns.
  await page.evaluate(() => {
    window.frames60 = { work: [], times: [] };
  });
  await expect
    .poll(() => page.evaluate(() => window.frames60.times.length), { timeout: 20_000 })
    .toBeGreaterThan(60);
  const { work, times } = await page.evaluate(() => window.frames60);
  await page.keyboard.up("d");

  const part = (values: number[], share: number) =>
    values.sort((a, b) => a - b)[Math.floor(values.length * share)] ?? Number.NaN;
  const intervals = times.slice(1).map((time, i) => time - (times[i] ?? 0));
  const numbers = [part(work, 0.5), part(work, 0.95), part(intervals, 0.5), part(intervals, 0.95)];
  const [median, high, interval, longInterval] = numbers.map((value) => value.toFixed(1));
  const report = `script per frame ${median} ms (95%: ${high}), frame time ${interval} ms (95%: ${longInterval})`;
  test.info().annotations.push({ type: "frame times", description: report });
  console.log(`[${test.info().project.name}] ${report}`);

  // A frame lasts 16.7 ms at 60 fps. Only our own work has a limit here: test machines have no
  // graphics card, so the time between frames says how fast they imitate one.
  expect(part(work, 0.5)).toBeLessThan(8);
});

declare global {
  interface Window {
    frames60: { work: number[]; times: number[] };
  }
}

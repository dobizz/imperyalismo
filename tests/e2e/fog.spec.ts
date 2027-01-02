import type { Page } from "@playwright/test";
import { type Size, type View, wheelFactor, zoomAt } from "../../web/src/game/camera";
import { HEX_WIDTH, hexCentre, type Place } from "../../web/src/game/hex";
import { hexDistance, type SentUnit } from "../../web/src/game/testView";
import { MAP_COLUMNS, MAP_ROWS } from "../../web/src/game/worldMap";
import { expect, test } from "./fixtures";
import { drawFrames, forgetFrames, frameCost, measureFrames } from "./frameCost";
import { colours, readColours } from "./pixels";
import {
  HOME,
  ID,
  type Level,
  levelOf,
  playServer,
  SIGHT,
  snapshot,
  terrainAt,
} from "./playServer";
import { mapReady } from "./ready";
import { calmMap } from "./tour";

// Like map.spec.ts, these tests compare flat colours on the screen with what the server has sent.
// That is the same on macOS and Linux, which stored images are not.

const screen: Size = { width: 800, height: 450 };
test.use({ viewport: screen });
test.describe.configure({ timeout: 120_000 }); // A very busy computer draws only a few frames a second.

const SEA = { terrain: colours.length - 1, province: "sea", owner: "" };
const START: View = { ...hexCentre(HOME.column, HOME.row), zoom: 0.75 };
const MINIMAP = { left: 800 - 12 - 300, top: 450 - 12 - 108, width: 300, height: 108 };

type Colour = number[];
const RED: Colour = [0xa7, 0x2d, 0x26];
const BLUE: Colour = [0x18, 0x4b, 0xc1];
/** The rim around the player's own units. */
const RIM: Colour = [0xff, 0xf3, 0xcf];
const UNEXPLORED = colours[0] ?? [];
const FOG: Colour = [24, 22, 34];

const mix = (a: Colour, b: Colour, share: number) =>
  a.map((value, i) => value + ((b[i] ?? 0) - value) * share);
/** What fog makes of a colour, between its stripes and on them. */
const fogged = (colour: Colour) => mix(colour, FOG, 0.42);
const striped = (colour: Colour) => mix(fogged(colour), FOG, 0.45);
const terrainColour = (place: Place) => colours[terrainAt(place)] ?? [];
const distance = (a: Colour, b: Colour) => Math.hypot(...a.map((value, i) => value - (b[i] ?? 0)));
const share = (pixels: Colour[], colour: Colour, within = 12) =>
  pixels.filter((pixel) => distance(pixel, colour) < within).length / pixels.length;

const onlyInProduction = () =>
  test.skip(test.info().project.name !== "production", "the same in both builds");

async function openMatch(page: Page) {
  await page.goto(`/match/${ID}`);
  await mapReady(page);
}

/** Points on a hex, none nearer to its edge than a sixth of its width. */
function pointsOn({ column, row }: Place, view: View) {
  const centre = hexCentre(column, row);
  const points: { x: number; y: number }[] = [];
  for (let dx = -20; dx <= 20; dx += 2.5) {
    for (let dy = -20; dy <= 20; dy += 2.5) {
      points.push({
        x: (centre.x + dx - view.x) * view.zoom + screen.width / 2,
        y: (centre.y + dy - view.y) * view.zoom + screen.height / 2,
      });
    }
  }
  return points;
}

/** The hexes that are on the screen as a whole, and not under a bar, a switch or the minimap. */
async function hexesInView(page: Page, view: View): Promise<Place[]> {
  const places: Place[] = [];
  const covered = await Promise.all(
    [
      page.locator(".match-bar"),
      ...["Units", "Supply"].map((name) => page.getByRole("region", { name })),
    ].map((bar) => bar.boundingBox()),
  );
  for (let row = 0; row < MAP_ROWS; row++) {
    for (let column = 0; column < MAP_COLUMNS; column++) {
      const free = pointsOn({ column, row }, view).every(
        ({ x, y }) =>
          x > 0 &&
          x < screen.width &&
          y > 0 &&
          y < screen.height &&
          (x < MINIMAP.left - 4 || y < MINIMAP.top - 4) &&
          covered.every(
            (box) =>
              box &&
              (x < box.x - 4 ||
                x > box.x + box.width + 4 ||
                y < box.y - 4 ||
                y > box.y + box.height + 4),
          ),
      );
      if (free) {
        places.push({ column, row });
      }
    }
  }
  return places;
}

async function readHexes(page: Page, places: Place[], view: View): Promise<Colour[][]> {
  const points = places.map((place) => pointsOn(place, view));
  const pixels = await readColours(page, points.flat());
  let at = 0;
  return points.map(({ length }) => {
    at += length;
    return pixels.slice(at - length, at);
  });
}

const readHex = async (page: Page, place: Place, view = START) =>
  (await readHexes(page, [place], view))[0] ?? [];

/** Says which level of fog a hex shows, or what is wrong with it. */
function shownLevel(place: Place, pixels: Colour[]): Level | string {
  const terrain = terrainColour(place);
  if (share(pixels, UNEXPLORED, 4) === 1) {
    return "unexplored";
  }
  // Marks of the terrain cover a part of each hex.
  if (share(pixels, terrain) > 0.5) {
    return "visible";
  }
  const [between, on] = [share(pixels, fogged(terrain)), share(pixels, striped(terrain))];
  if (between > 0.25 && on > 0.08 && share(pixels, terrain) === 0) {
    return "explored";
  }
  return `unclear: ${between.toFixed(2)} between stripes, ${on.toFixed(2)} on them`;
}

test("each level of fog looks as the server says, on every hex", async ({ page }) => {
  onlyInProduction();
  await playServer(page, () => snapshot());
  await openMatch(page);
  await calmMap(page);
  // The town covers its hex, and its name the ones below.
  const places = (await hexesInView(page, START)).filter((place) => hexDistance(place, HOME) > 1);
  await expect(async () => {
    const seen = await readHexes(page, places, START);
    const wrong = places.flatMap((place, i) => {
      const [is, shown] = [levelOf(place, SIGHT), shownLevel(place, seen[i] ?? [])];
      return is === shown
        ? []
        : [`row ${place.row}, column ${place.column} is ${is} but looks ${shown}`];
    });
    expect(wrong).toEqual([]);
  }).toPass({ timeout: 20_000 });
  for (const level of ["unexplored", "explored", "visible"] as const) {
    expect(places.filter((place) => levelOf(place, SIGHT) === level).length).toBeGreaterThan(8);
  }
  await test.info().attach("fog.png", { body: await page.screenshot(), contentType: "image/png" });
});

test("the minimap shows the same three levels", async ({ page }) => {
  onlyInProduction();
  const sight = { explored: 50, visible: 25 };
  // All sea, so that only the fog changes the colour.
  await playServer(page, () => snapshot({}, sight, () => SEA));
  await openMatch(page);
  await calmMap(page);
  const light = (pixels: Colour[]) =>
    pixels.map(([r = 0, g = 0, b = 0]) => 0.3 * r + 0.6 * g + 0.1 * b);
  const area = async (place: Place) => {
    const { x, y } = hexCentre(place.column, place.row);
    const middle = {
      x: MINIMAP.left + (x / (MAP_COLUMNS * HEX_WIDTH)) * MINIMAP.width,
      y: MINIMAP.top + (y / hexCentre(0, MAP_ROWS).y) * MINIMAP.height,
    };
    const points: { x: number; y: number }[] = [];
    for (let dx = -4; dx <= 4; dx++) {
      for (let dy = -4; dy <= 4; dy++) {
        points.push({ x: middle.x + dx, y: middle.y + dy });
      }
    }
    return readColours(page, points);
  };
  const row = HOME.row - 6;
  const unexplored = await area({ column: 90, row });
  expect(share(unexplored, UNEXPLORED)).toBe(1);

  const explored = light(await area({ column: 136, row }));
  const visible = light(await area({ column: 162, row }));
  const ocean = light([colours.at(-1) ?? []])[0] ?? 0;
  expect(Math.max(...explored)).toBeLessThan(0.8 * ocean);
  expect(Math.max(...explored) - Math.min(...explored)).toBeGreaterThan(8);
  expect(Math.min(...visible)).toBeGreaterThan(0.9 * ocean);
});

const unit = (id: number, dx: number, dy: number, owner: string, type: string): SentUnit => ({
  ...{ id: BigInt(id), owner, type },
  ...{ column: HOME.column + dx, row: HOME.row + dy },
});
const at = (dx: number, dy: number): Place => ({ column: HOME.column + dx, row: HOME.row + dy });

test("units show their owner, stacks, and faded where they were seen last", async ({ page }) => {
  onlyInProduction();
  const units = [
    unit(1, -2, 0, "ming", "bombards"),
    unit(2, 2, 0, "mali", "lancers"),
    unit(3, 0, 2, "ming", "pikemen"),
    unit(4, 0, 2, "ming", "pikemen"),
    unit(5, 0, 2, "mali", "archers"),
    unit(6, -1, -2, "ming", "galleys"),
    unit(7, 0, 0, "ming", "archers"),
    ...["pikemen", "archers", "lancers", "bombards", "galleys", "settlers"].map((type, i) =>
      unit(10 + i, 1, -2, i % 2 ? "ming" : "mali", type),
    ),
  ];
  const lastSeenUnits = [
    unit(0, 5, 0, "mali", "lancers"),
    unit(0, 5, 0, "mali", "lancers"),
    unit(0, -5, 0, "mali", "pikemen"),
  ];
  const server = await playServer(page, () => snapshot({ units, lastSeenUnits }));
  await openMatch(page);
  await calmMap(page);

  const own = at(-2, 0);
  await expect(async () => {
    const pixels = await readHex(page, own);
    expect(share(pixels, RED)).toBeGreaterThan(0.12);
    expect(share(pixels, RIM)).toBeGreaterThan(0.02);
  }).toPass({ timeout: 20_000 });
  const foreign = await readHex(page, at(2, 0));
  expect(share(foreign, BLUE)).toBeGreaterThan(0.12);
  expect(share(foreign, RIM)).toBe(0);
  const both = await readHex(page, at(0, 2));
  expect(share(both, RED)).toBeGreaterThan(0.04);
  expect(share(both, BLUE)).toBeGreaterThan(0.04);

  // A memory lets the fog shine through. No live unit is that faint.
  const memory = at(-5, 0);
  const ground = terrainColour(memory);
  const faint = [fogged(ground), striped(ground)].map((colour) => mix(colour, BLUE, 0.55));
  const remembered = await readHex(page, memory);
  expect(share(remembered, BLUE)).toBe(0);
  expect(faint.reduce((sum, colour) => sum + share(remembered, colour), 0)).toBeGreaterThan(0.1);
  await test
    .info()
    .attach("units.png", { body: await page.screenshot(), contentType: "image/png" });
  await page.mouse.move(400, 225);
  await page.mouse.wheel(0, -300);
  await page.waitForTimeout(1000);
  await test.info().attach("near.png", { body: await page.screenshot(), contentType: "image/png" });

  // Once the hex is visible, nobody is there. A unit that is out of view is gone at once.
  const index = memory.row * MAP_COLUMNS + memory.column;
  server.send({
    case: "viewDelta",
    value: {
      ...{ sequence: 2, tick: 101 },
      changedHexes: [{ stretches: [index, 1], visible: true }],
      removedUnits: [2n],
    },
  });
  const near = zoomAt(START, wheelFactor(-300), { x: 400, y: 225 }, screen);
  await expect(async () => {
    expect(shownLevel(at(2, 0), await readHex(page, at(2, 0), near))).toBe("visible");
  }).toPass({ timeout: 20_000 });
});

declare global {
  interface Window {
    /** How far to the right the red ship was drawn in each frame. */
    path: number[];
    /** Stops the clock of the map. From then on, time passes only in {@link playUntil}. */
    stopTime: () => Promise<void>;
    /** Lets time pass until so many milliseconds after it was stopped, with a frame every FRAME milliseconds. */
    playUntil: (time: number) => Promise<void>;
    mostCanvases: number;
  }
}

/** The time between two frames that the test draws, in milliseconds. Each tick has five of them. */
const FRAME = 40;

/**
 * Lets a test say when frames are drawn and what time it is then, and notes where the ship is in each of them. So how
 * many frames there are, and how late a view comes, does not depend on how busy the computer is.
 */
async function controlTime(page: Page) {
  await page.addInitScript((frame) => {
    window.path = [];
    const waiting: FrameRequestCallback[] = [];
    const request = window.requestAnimationFrame.bind(window);
    const clock = performance.now.bind(performance);
    const pause = () => new Promise((resolve) => setTimeout(resolve));
    let stopped: number | undefined;
    let passed = 0;
    performance.now = () => (stopped === undefined ? clock() : stopped + passed);
    window.requestAnimationFrame = (callback) =>
      stopped === undefined ? request(callback) : waiting.push(callback);

    const note = () => {
      const canvas = document.querySelector("canvas");
      if (!canvas?.width) {
        throw new Error("there is no map");
      }
      // The picture of WebGL lasts until this task ends.
      const strip = new OffscreenCanvas(canvas.width, 24);
      const context = strip.getContext("2d", { willReadFrequently: true });
      context?.drawImage(canvas, 0, (24 - canvas.height) / 2);
      const data = context?.getImageData(0, 0, strip.width, 24).data ?? [];
      let sum = 0;
      let count = 0;
      for (let i = 0; i < data.length; i += 4) {
        const [red = 0, green = 0, blue = 0] = [data[i], data[i + 1], data[i + 2]];
        if (red > 150 && green < 90 && blue < 80) {
          sum += (i / 4) % strip.width;
          count++;
        }
      }
      window.path.push(sum / count);
    };

    window.stopTime = async () => {
      stopped = clock();
      // The browser still draws the frame that the map has asked it for. The next one waits.
      while (waiting.length === 0) {
        await pause();
      }
    };
    let next = frame;
    window.playUntil = async (time) => {
      for (; next <= time; next += frame) {
        passed = next;
        for (const callback of waiting.splice(0)) {
          callback(performance.now());
        }
        note();
        await pause();
      }
      passed = time;
    };
  }, FRAME);
}

test("a unit moves smoothly although views arrive up to 150 ms late", async ({ page }) => {
  onlyInProduction();
  await controlTime(page);
  // Only sea and one ship, so that all red pixels are its own. It starts in the middle.
  const ship = unit(1, 0, 0, "ming", "galleys");
  const sight = { explored: 20, visible: 20 };
  const server = await playServer(page, () =>
    snapshot({ units: [ship], towns: [] }, sight, () => SEA),
  );
  await openMatch(page);
  await page.evaluate(() => window.stopTime());

  const send = async (sequence: number, tick: number, column: number) => {
    const movedUnits = [{ id: 1n, column, row: HOME.row }];
    server.send({ case: "viewDelta", value: { sequence, tick, movedUnits } });
    // The map has a view before the bar shows its tick.
    await expect(page.locator(".match-bar"), `the view of tick ${tick} arrives`).toContainText(
      new RegExp(`tick ${tick}(?!\\d)`, "i"),
      { timeout: 30_000 },
    );
  };
  // After a gap the map judges anew how late views are. Without this one it would go by the time since the map opened.
  const first = 200;
  await send(2, first, HOME.column);

  // Seven hexes east and back again, one in each tick.
  const steps = 14;
  const lateness = [90, 0, 150, 20, 140, 0, 70, 150, 10, 120, 150, 0, 60, 150, 30];
  for (let step = 1; step <= steps; step++) {
    const due = 200 * step + (lateness[step] ?? 0);
    await page.evaluate((due) => window.playUntil(due), due);
    await send(2 + step, first + step, HOME.column + (step <= steps / 2 ? step : steps - step));
  }
  await page.evaluate((end) => window.playUntil(end), 200 * steps + 1000);

  const path = await page.evaluate(() => window.path);
  const start = path[0] ?? Number.NaN;
  const furthest = Math.max(...path);
  const journey = 7 * HEX_WIDTH * START.zoom;
  expect(Math.abs(furthest - start - journey)).toBeLessThan(0.1 * journey);
  expect(Math.abs((path.at(-1) ?? Number.NaN) - start)).toBeLessThan(1);

  // From its first step to its last one, the ship moves in every frame, and always at about the same speed. The middle of it is
  // known to half a pixel or so.
  const usual = (HEX_WIDTH * START.zoom * FRAME) / 200;
  const moves = path.slice(1).map((x, i) => x - (path[i] ?? Number.NaN));
  const moving = moves.slice(
    moves.findIndex((move) => Math.abs(move) > 1),
    moves.findLastIndex((move) => Math.abs(move) > 1) + 1,
  );
  console.log(`pixels in each frame of movement: ${moving.map((x) => x.toFixed(1)).join(" ")}`);
  expect(Math.abs(moving.length - (steps * 200) / FRAME)).toBeLessThan(5);
  for (const [i, move] of moving.entries()) {
    const ahead = i < moving.length / 2 ? move : -move;
    expect(ahead, `frame ${i} of movement`).toBeGreaterThan(0.7 * usual);
    expect(ahead, `frame ${i} of movement`).toBeLessThan(1.3 * usual);
  }
});

test("3,000 moving units leave most of each frame free", async ({ page }) => {
  onlyInProduction();
  // A very busy computer draws only two frames a second. Then it takes up to 175 seconds, and 130 more to measure again.
  test.setTimeout(420_000);
  // Imitating a graphics card takes far longer than our own work, and more so for each pixel.
  await page.setViewportSize({ width: 480, height: 300 });
  await measureFrames(page);
  const sight = { explored: 14, visible: 10 };
  const places: Place[] = [];
  for (let row = HOME.row - 8; row <= HOME.row + 8; row++) {
    for (let column = HOME.column - 8; column <= HOME.column + 8; column++) {
      if (hexDistance({ column, row }, HOME) <= 8) {
        places.push({ column, row });
      }
    }
  }
  const types = ["pikemen", "archers", "lancers", "bombards"];
  const units = Array.from({ length: 3000 }, (_, i) => ({
    ...(places[i % places.length] as Place),
    ...{ id: BigInt(i + 1), owner: i % 3 ? "ming" : "mali", type: types[i % 4] ?? "" },
  }));
  const server = await playServer(page, () => snapshot({ units }, sight));
  await openMatch(page);
  let [sent, tick, since] = [0, 100, Date.now()];
  // Each view comes at least four frames after the last one, on a slow computer too. Otherwise nearly all frames there would
  // be the costly ones that take in a view, and waste in the others would not show. Ticks last as long as the units glide.
  const march = async (views: number) => {
    for (const last = sent + views; sent < last; ) {
      sent++;
      tick += Math.max(1, Math.round((Date.now() - since) / 200));
      since = Date.now();
      const movedUnits = units.map(({ id, column, row }) => ({
        ...{ id, row, column: column + (sent % 2) },
      }));
      server.send({ case: "viewDelta", value: { sequence: 1 + sent, tick, movedUnits } });
      await drawFrames(page, 4, 150);
    }
  };
  const measure = async () => {
    await forgetFrames(page);
    await march(30);
    const cost = await frameCost(page);
    test.info().annotations.push({ type: "frame times", description: cost.report });
    console.log(cost.report);
    expect(cost.frames).toBeGreaterThan(20);
    return cost.ratio;
  };
  await march(10); // The browser is still compiling.
  // It is 0.9 to 1.65 on a Mac and on a runner of CI, and 2 to 3 if the map does the work for each unit twice or puts all
  // units together anew in each frame.
  const most = 1.8;
  let ratio = await measure();
  if (ratio >= most) {
    // Something else may have disturbed it. A map that has become slower is slow again.
    ratio = await measure();
  }
  expect(ratio).toBeLessThan(most);
});

test("entering and leaving a live match leaves nothing behind", async ({ page }) => {
  await page.addInitScript(() => {
    window.mostCanvases = 0;
    new MutationObserver(() => {
      const count = document.querySelectorAll("canvas").length;
      window.mostCanvases = Math.max(window.mostCanvases, count);
    }).observe(document, { childList: true, subtree: true });
  });
  const server = await playServer(page, () => snapshot());
  await page.goto("/");
  await page.evaluate((path) => {
    window.history.pushState(null, "", path);
    window.history.back();
  }, `/match/${ID}`);
  await expect(page).toHaveURL("/");
  for (let i = 0; i < 5; i++) {
    await page.goForward();
    await mapReady(page);
    expect(server.sockets().open).toBe(1);
    await page.goBack();
    await expect(page.locator("canvas")).toHaveCount(0);
    await expect.poll(() => server.sockets().open).toBe(0);
  }
  expect(await page.evaluate(() => window.mostCanvases)).toBe(1);
});

import type { Page } from "@playwright/test";
import { hexCentre, type Place } from "../../web/src/game/hex";
import type { SentUnit } from "../../web/src/game/testView";
import { OrderKind } from "../../web/src/net/gen/imperyalismo/v1/server_pb";
import { expect, test } from "./fixtures";
import { HOME, ID, playServer, snapshot } from "./playServer";

// A made-up server sends the views of a battle, because a real one of this size takes hours to set up.
// See fog.spec.ts for how the map draws them.

const screen = { width: 1440, height: 900 };
test.use({ viewport: screen });
test.describe.configure({ timeout: 60_000 });

const ZOOM = 0.75; // That of the map at the start.
/** All that the player sees is around HOME. */
const SIGHT = { explored: 20, visible: 16 };
const FULL = 10_000;
const WAR = { wars: [{ aggressor: "mali", defender: "ming", sinceTick: 1 }] };

/** Where the middle of a hex is on the screen. */
function onScreen(place: Place) {
  const at = hexCentre(place.column, place.row);
  const home = hexCentre(HOME.column, HOME.row);
  return {
    x: screen.width / 2 + (at.x - home.x) * ZOOM,
    y: screen.height / 2 + (at.y - home.y) * ZOOM,
  };
}

declare global {
  interface Window {
    fight: { work: number[]; times: number[]; made: number; sounds: number };
    /** Places on the map where a mark would show, while they are watched. */
    marks: {
      spots: { x: number; y: number }[];
      on: boolean;
      /** The colours of the first frame. */
      bare?: number[][];
      /** Where the last frame has another colour, and where any has had one. */
      now: boolean[];
      ever: boolean[];
    };
  }
}

/**
 * Looks at some places in each frame, inside the task that has drawn it. A screenshot takes so long on a busy
 * machine that it can fall between two rounds of the battle every time.
 */
async function watchMarks(page: Page) {
  await page.addInitScript(() => {
    window.marks = { spots: [], on: false, now: [], ever: [] };
    const original = window.requestAnimationFrame.bind(window);
    window.requestAnimationFrame = (callback) =>
      original((time) => {
        callback(time);
        const { marks } = window;
        const canvas = document.querySelector("canvas");
        if (!marks.on || !canvas?.width) {
          return;
        }
        const copy = new OffscreenCanvas(canvas.width, canvas.height);
        const context = copy.getContext("2d", { willReadFrequently: true });
        context?.drawImage(canvas, 0, 0);
        const data = context?.getImageData(0, 0, copy.width, copy.height).data;
        const colours = marks.spots.map(({ x, y }) => {
          const at = 4 * (Math.floor(y) * copy.width + Math.floor(x));
          return [...(data?.slice(at, at + 3) ?? [])];
        });
        marks.bare ??= colours;
        marks.now = colours.map((colour, i) => {
          const bare = marks.bare?.[i] ?? [];
          return Math.hypot(...colour.map((value, at) => value - (bare[at] ?? 0))) > 60;
        });
        marks.ever = marks.now.map((is, i) => is || Boolean(marks.ever[i]));
      });
  });
}

/** Starts to watch some places, which must have no marks yet. */
async function startWatching(page: Page, spots: { x: number; y: number }[]) {
  await page.evaluate((spots) => {
    window.marks = { spots, on: true, now: [], ever: [] };
  }, spots);
  await expect.poll(() => page.evaluate(() => window.marks.now.length)).toBe(spots.length);
}

/** Measures the scripts of each frame, and counts the sounds and what is made on the graphics card. */
async function measure(page: Page) {
  await page.addInitScript(() => {
    window.fight = { work: [], times: [], made: 0, sounds: 0 };
    const { prototype } = WebGLRenderingContext;
    for (const name of ["createTexture", "createBuffer", "createProgram"] as const) {
      const original = prototype[name] as () => WebGLBuffer;
      (prototype as unknown as Record<string, unknown>)[name] = function (this: unknown) {
        window.fight.made++;
        return original.call(this);
      };
    }
    const start = AudioBufferSourceNode.prototype.start;
    AudioBufferSourceNode.prototype.start = function (...when) {
      window.fight.sounds += Number(!this.loop); // Music loops.
      start.apply(this, when);
    };
    const original = window.requestAnimationFrame.bind(window);
    window.requestAnimationFrame = (callback) =>
      original((time) => {
        const start = performance.now();
        callback(time);
        window.fight.work.push(performance.now() - start);
        window.fight.times.push(time);
      });
  });
}

type Sent = Parameters<Awaited<ReturnType<typeof playServer>>["send"]>[0];
type Moved = NonNullable<Extract<Sent, { case: "viewDelta" }>["value"]["movedUnits"]>[number];

async function openBattle(page: Page, units: SentUnit[]) {
  // The player's own town, so that the map starts there. The land is flat, for the colours.
  const plain = () => ({ terrain: 1, province: "field", owner: "ming" });
  // Nobody has signed in, so the real server would refuse it. The map does not wait for it.
  await page.route("**/api/catalogue", () => {});
  let tick = 100;
  let sequence = 1;
  // A busy page may connect again. Then the views go on from where they are.
  const first = () => snapshot({ units, warfare: WAR, tick, sequence }, SIGHT, plain);
  const server = await playServer(page, first);
  await page.goto(`/match/${ID}`);
  await expect(page.getByLabel("Minimap")).toBeVisible();
  return {
    /** Sends the next view. */
    next(movedUnits: Moved[] = []) {
      server.send({
        case: "viewDelta",
        value: { sequence: ++sequence, tick: ++tick, movedUnits },
      });
      return tick;
    },
  };
}

/** Two lines of 100 units each that face each other. Own units have the order to attack. */
function armies() {
  const units: SentUnit[] = [];
  const types = ["pikemen", "archers", "lancers", "field_guns"];
  for (let i = 0; i < 100; i++) {
    // Ten rows of ten pairs, side by side.
    const column = HOME.column - 10 + 2 * (i % 10);
    const row = HOME.row - 5 + Math.floor(i / 10);
    const type = types[i % types.length] ?? "";
    const [own, foe] = [BigInt(i + 1), BigInt(i + 101)];
    units.push({
      ...{ id: own, column, row, type, owner: "ming", strength: FULL, fullStrength: FULL },
      ...{ morale: 1000, order: { kind: OrderKind.ATTACK, target: foe } },
    });
    units.push({ id: foe, column: column + 1, row, type, owner: "mali", strength: 4 });
  }
  return units;
}

test("200 fighting units leave most of each frame free, and make nothing new", async ({ page }) => {
  await watchMarks(page);
  await measure(page);
  const units = armies();
  expect(units).toHaveLength(200);
  for (const { column = 0, row = 0 } of units) {
    const { x, y } = onScreen({ column, row });
    expect(Math.min(x, screen.width - x, y, screen.height - y)).toBeGreaterThan(20);
  }
  const battle = await openBattle(page, units);
  // The interface asks the browser for permission to make sound with this, as a player would.
  await page.mouse.click(5, screen.height / 2);

  /** A second of the battle: every unit is hit once, and a few own ones rout. */
  const round = async (number: number) => {
    for (let i = 0; i < 5; i++) {
      battle.next(
        i > 0
          ? []
          : units.map(({ id = 0n, column = 0, row = 0, owner }) => ({
              ...{ id, column, row },
              strength: owner === "ming" ? FULL - 100 * number : 4 - (number % 4),
              ...(owner === "ming" ? { routed: (Number(id) + number) % 10 === 0 } : {}),
            })),
      );
      await page.waitForTimeout(200);
    }
  };
  // Above each figure, where only the rays of damage reach.
  const spots = units.map(({ column = 0, row = 0 }) => {
    const { x, y } = onScreen({ column, row });
    return { x, y: y - 20 };
  });
  await startWatching(page, spots);
  // Reading the picture takes time, so nothing is watched while the frames are measured.
  const watch = (on: boolean) =>
    page.evaluate((on) => {
      window.marks.on = on;
    }, on);
  await watch(false);
  await round(1);
  await round(2);
  const before = await page.evaluate(() => {
    const { made } = window.fight;
    window.fight = { work: [], times: [], made: 0, sounds: 0 };
    return made;
  });
  // The counter counts.
  expect(before).toBeGreaterThan(0);
  for (let number = 3; number <= 9; number++) {
    await round(number);
  }
  const { work, times, made, sounds } = await page.evaluate(() => window.fight);

  const part = (values: number[], share: number) =>
    [...values].sort((a, b) => a - b)[Math.floor(values.length * share)] ?? Number.NaN;
  const intervals = times.slice(1).map((time, i) => time - (times[i] ?? 0));
  const numbers = [part(work, 0.5), part(work, 0.95), part(intervals, 0.5), part(intervals, 0.95)];
  const [median, high, interval, longInterval] = numbers.map((value) => value.toFixed(1));
  const seconds = ((times.at(-1) ?? 0) - (times[0] ?? 0)) / 1000;
  const renderer = await page.evaluate(() => {
    const gl = document.createElement("canvas").getContext("webgl");
    const names = gl?.getExtension("WEBGL_debug_renderer_info");
    return names ? String(gl?.getParameter(names.UNMASKED_RENDERER_WEBGL)) : "unknown";
  });
  const report = [
    `script per frame ${median} ms (95%: ${high})`,
    `frame time ${interval} ms (95%: ${longInterval})`,
    `${(intervals.length / seconds).toFixed(1)} fps over ${seconds.toFixed(1)} s`,
    `${intervals.filter((time) => time > 25).length} of ${intervals.length} frames late`,
    `${sounds} sounds`,
    renderer,
  ].join(", ");
  test.info().annotations.push({ type: "frame times", description: report });
  console.log(`[${test.info().project.name}] ${report}`);

  expect(work.length).toBeGreaterThan(20);
  expect(made).toBe(0);
  // As in map.spec.ts: a frame lasts 16.7 ms at 60 fps, and only our own work has a limit here.
  expect(part(work, 0.5)).toBeLessThan(8);
  // 200 units at a time, and still only a few sounds a second.
  expect(sounds).toBeGreaterThan(0);
  expect(sounds / seconds).toBeLessThan(8);

  // All that would say little if there were no marks. The unit in the town stands beside its spot.
  await watch(true);
  for (let number = 10; number < 14; number++) {
    await round(number);
  }
  const marked = await page.evaluate(() => window.marks.ever.filter(Boolean).length);
  expect(marked).toBeGreaterThanOrEqual(199);
});

for (const reducedMotion of ["no-preference", "reduce"] as const) {
  test(`shows an attack, damage and a rout, with motion: ${reducedMotion}`, async ({ page }) => {
    await page.emulateMedia({ reducedMotion });
    await watchMarks(page);
    const attacker = { column: HOME.column, row: HOME.row - 3 };
    const target = { column: HOME.column + 1, row: HOME.row - 3 };
    const fleeing = { column: HOME.column - 3, row: HOME.row };
    const lonely = { column: HOME.column, row: HOME.row + 3 };
    const own = { type: "pikemen", owner: "ming", strength: FULL, fullStrength: FULL, morale: 500 };
    const battle = await openBattle(page, [
      { ...own, ...attacker, id: 1n, order: { kind: OrderKind.ATTACK, target: 2n } },
      { ...target, id: 2n, type: "archers", owner: "mali", strength: 4 },
      { ...own, ...fleeing, id: 3n },
      { ...own, ...lonely, id: 4n },
    ]);
    // Between the two, beside the unit that is hit by nobody in sight, and beside the arms of a rout.
    const between = onScreen(attacker);
    const spots = [
      { x: between.x + 24, y: between.y },
      { x: onScreen(lonely).x, y: onScreen(lonely).y - 20 },
      { x: onScreen(fleeing).x - 23, y: onScreen(fleeing).y + 1 },
    ];
    battle.next();
    await startWatching(page, spots);
    const marks = () => page.evaluate(() => window.marks);

    // Until the tick of the next round, in which the attack goes on.
    for (let i = 1; i <= 6; i++) {
      battle.next([
        { id: 3n, ...fleeing, routed: true },
        { id: 4n, ...lonely, strength: FULL - i },
      ]);
    }
    await expect.poll(async () => (await marks()).ever).toEqual([true, true, true]);
    // When nothing more happens, nothing is left of it.
    await expect.poll(async () => (await marks()).now).toEqual([false, false, false]);
  });
}

import { setTimeout as sleep } from "node:timers/promises";
import type { Page } from "@playwright/test";
import { hexCentre, type Place } from "../../web/src/game/hex";
import type { SentUnit } from "../../web/src/game/testView";
import { OrderKind, UnitEnd } from "../../web/src/net/gen/imperyalismo/v1/server_pb";
import { expect as baseExpect, test } from "./fixtures";
import { drawFrames, forgetFrames, frameCost, measureFrames } from "./frameCost";
import { HOME, ID, playServer, snapshot } from "./playServer";
import { mapReady } from "./ready";

// A made-up server sends the views of a battle, because a real one of this size takes hours to set up.
// See fog.spec.ts for how the map draws them.

// Just large enough for the two armies. Imitating a graphics card takes longer for each pixel.
const screen = { width: 1040, height: 520 };
test.use({ viewport: screen });
// A very busy computer draws only two frames a second. Then the long test here takes a minute.
test.describe.configure({ timeout: 180_000 });
const expect = baseExpect.configure({ timeout: 30_000 });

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
    fight: { made: number; sounds: number };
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
  await measureFrames(page);
  await page.addInitScript(() => {
    window.fight = { made: 0, sounds: 0 };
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
  });
}

type Sent = Parameters<Awaited<ReturnType<typeof playServer>>["send"]>[0];
type Delta = Extract<Sent, { case: "viewDelta" }>["value"];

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
  await mapReady(page);
  return {
    /** Sends the next view. */
    next(changes: Delta = {}) {
      server.send({
        case: "viewDelta",
        value: { ...changes, sequence: ++sequence, tick: ++tick },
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

  const isRouted = (id: bigint, number: number) => (Number(id) + number) % 10 === 0;
  /** A second of the battle: every unit is hit once, and a few own ones rout. */
  const round = async (number: number) => {
    for (let i = 0; i < 5; i++) {
      battle.next(
        i > 0
          ? {}
          : {
              movedUnits: units.map(({ id = 0n, column = 0, row = 0, owner }) => ({
                ...{ id, column, row },
                strength: owner === "ming" ? FULL - 100 * number : 4 - (number % 4),
                ...(owner === "ming" ? { routed: isRouted(id, number) } : {}),
              })),
              strikes: units
                .filter(({ id = 0n, owner }) => owner === "ming" && !isRouted(id, number))
                .map(({ id = 0n }) => ({ unit: id, target: id + 100n })),
            },
      );
      await sleep(200);
    }
    // So that a busy computer also draws frames in which nothing starts.
    await drawFrames(page, 4);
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
    window.fight = { made: 0, sounds: 0 };
    return made;
  });
  await forgetFrames(page);
  // The counter counts.
  expect(before).toBeGreaterThan(0);
  for (let number = 3; number <= 9; number++) {
    await round(number);
  }
  const { ratio, report: cost, frames, times, sent } = await frameCost(page);
  const { made, sounds } = await page.evaluate(() => window.fight);

  const seconds = ((times.at(-1) ?? 0) - (times[0] ?? 0)) / 1000;
  const report = [
    cost,
    `${(frames / seconds).toFixed(1)} fps over ${seconds.toFixed(1)} s`,
    `${sounds} sounds`,
  ].join(", ");
  test.info().annotations.push({ type: "frame times", description: report });
  console.log(`[${test.info().project.name}] ${report}`);

  expect(frames).toBeGreaterThan(20);
  expect(made).toBe(0);
  // As in map.spec.ts. It is 0.4 to 0.75 here too.
  expect(ratio).toBeLessThan(1);
  // It is 22 to 25 kB. Marks that stay when they are over make it grow with each round, to 210 kB here.
  expect(sent).toBeLessThan(50_000);
  // 200 units at a time, and still only a few sounds a second.
  expect(sounds).toBeGreaterThan(0);
  expect(sounds / seconds).toBeLessThan(8);

  // All that would say little if there were no marks. The unit in the town stands beside its spot.
  await watch(true);
  let marked = 0;
  for (let number = 10; number < 14 && marked < 199; number++) {
    await round(number);
    marked = await page.evaluate(() => window.marks.ever.filter(Boolean).length);
  }
  expect(marked).toBeGreaterThanOrEqual(199);
});

for (const reducedMotion of ["no-preference", "reduce"] as const) {
  test(`shows an attack, damage, a rout and a loss, with motion: ${reducedMotion}`, async ({
    page,
  }) => {
    await page.emulateMedia({ reducedMotion });
    await watchMarks(page);
    const attacker = { column: HOME.column, row: HOME.row - 3 };
    const target = { column: HOME.column + 1, row: HOME.row - 3 };
    const fleeing = { column: HOME.column - 3, row: HOME.row };
    const lonely = { column: HOME.column, row: HOME.row + 3 };
    const falling = { column: HOME.column + 3, row: HOME.row };
    const own = { type: "pikemen", owner: "ming", strength: FULL, fullStrength: FULL, morale: 500 };
    const battle = await openBattle(page, [
      { ...own, ...attacker, id: 1n, order: { kind: OrderKind.ATTACK, target: 2n } },
      { ...target, id: 2n, type: "archers", owner: "mali", strength: 4 },
      { ...own, ...fleeing, id: 3n },
      { ...own, ...lonely, id: 4n },
      { ...own, ...falling, id: 5n },
    ]);
    // Between the two, beside the unit that is hit by nobody in sight, beside the arms of a rout, and
    // at the end of a stroke that reaches out from where the lost unit was.
    const between = onScreen(attacker);
    const spots = [
      { x: between.x + 24, y: between.y },
      { x: onScreen(lonely).x, y: onScreen(lonely).y - 20 },
      { x: onScreen(fleeing).x - 23, y: onScreen(fleeing).y + 1 },
      { x: onScreen(falling).x + 14, y: onScreen(falling).y + 14 },
    ];
    battle.next();
    await startWatching(page, spots);
    const marks = () => page.evaluate(() => window.marks);

    for (let i = 1; i <= 6; i++) {
      battle.next({
        movedUnits: [
          { id: 3n, ...fleeing, routed: true },
          { id: 4n, ...lonely, strength: FULL - i },
        ],
        // The server names them with the round.
        strikes: i === 5 ? [{ unit: 1n, target: 2n }] : [],
        ...(i === 5 ? { removedUnits: [5n], lostUnits: [{ unit: 5n, reason: UnitEnd.FELL }] } : {}),
      });
    }
    await expect.poll(async () => (await marks()).ever).toEqual([true, true, true, true]);
    // When nothing more happens, nothing is left of it.
    await expect.poll(async () => (await marks()).now).toEqual([false, false, false, false]);
  });
}

import { describe, expect, test } from "vitest";
import { HEX_WIDTH, hexCentre, type Place, WORLD_WIDTH } from "./hex";
import { DELAY, Motion, TICK } from "./motion";
import { MAP_COLUMNS } from "./worldMap";

const at = (column: number, row = 10): Place => ({ column, row });
const one = (place: Place) => new Map([["a", place]]);
/** The speed of a unit that moves one hex in each tick, in the world per millisecond. */
const SPEED = HEX_WIDTH / TICK;

/** The same row of numbers from 0 to 1 in every run. */
function randomNumbers(seed: number) {
  let state = seed;
  return () => {
    state = (state * 48271) % 2147483647;
    return state / 2147483647;
  };
}

/** Plays views that arrive at given times to 60 frames a second. Returns x in each frame. */
function play(
  views: readonly { tick: number; place: Place; arrives: number }[],
  until: number,
  frame = 1000 / 60,
) {
  const motion = new Motion<string>();
  const path: { now: number; x: number }[] = [];
  let next = 0;
  for (let now = views[0]?.arrives ?? 0; now < until; now += frame) {
    for (let view = views[next]; view && view.arrives <= now; view = views[++next]) {
      motion.receive(one(view.place), view.tick, view.arrives);
    }
    motion.advance(now);
    path.push({ now, x: motion.position("a").x });
  }
  return path;
}

/** Views of a unit that goes one hex east in each tick. They keep their order, as in a socket. */
function march(ticks: number, lateness: (tick: number) => number) {
  let last = 0;
  return Array.from({ length: ticks }, (_, tick) => {
    last = Math.max(last, 5000 + tick * TICK + lateness(tick));
    return { tick: 100 + tick, place: at(20 + tick), arrives: last };
  });
}

describe("with views that arrive up to 150 ms late", () => {
  const steps = (path: { now: number; x: number }[]) =>
    path.slice(1).map(({ now, x }, i) => {
      const last = path[i] as { now: number; x: number };
      return { now, step: x - last.x, speed: (x - last.x) / (now - last.now) };
    });

  test.each([1, 2, 3, 4, 5, 6, 7, 8])("a unit never stops, jumps or turns back (%i)", (seed) => {
    const random = randomNumbers(seed * 7919);
    const ticks = 150;
    const path = play(
      march(ticks, () => 150 * random()),
      5000 + (ticks - 1) * TICK,
    );
    const moving = steps(path).filter(({ now }) => now > 5000 + DELAY + 2 * TICK);
    expect(moving.length).toBeGreaterThan(1000);
    for (const { speed } of moving) {
      expect(speed).toBeGreaterThan(0.89 * SPEED);
      expect(speed).toBeLessThan(1.11 * SPEED);
    }
  });

  test("it is never drawn beyond the newest view, and little behind it", () => {
    const random = randomNumbers(99);
    const views = march(100, () => 150 * random());
    for (const { now, x } of play(views, 24_000).slice(100)) {
      const newest = views.filter(({ arrives }) => arrives <= now).at(-1);
      const behind = hexCentre(newest?.place.column ?? 0, 10).x - x;
      expect(behind).toBeGreaterThanOrEqual(0);
      expect(behind).toBeLessThan(3.1 * HEX_WIDTH);
    }
  });

  test("a view that is far too late stops it, and after that it goes on without a jump", () => {
    const path = play(
      march(80, (tick) => (tick === 30 ? 700 : 0)),
      5000 + 79 * TICK,
    );
    const all = steps(path);
    expect(all.some(({ now, step }) => now > 11_000 && step === 0)).toBe(true);
    for (const { step, speed } of all) {
      expect(step).toBeGreaterThanOrEqual(0);
      expect(speed).toBeLessThan(1.11 * SPEED);
    }
    // The delay is right again a few seconds later.
    for (const { speed } of all.filter(({ now }) => now > 18_000)) {
      expect(speed).toBeGreaterThan(0.89 * SPEED);
    }
  });

  test("a server that lost time does not make units stutter for good", () => {
    // Every view after the 30th comes a second later, because the match skipped that time.
    const path = play(
      march(120, (tick) => (tick >= 30 ? 1000 : 0)),
      5000 + 119 * TICK,
    );
    const later = steps(path).filter(({ now }) => now > 5000 + 45 * TICK + 1000);
    for (const { speed } of later) {
      expect(speed).toBeGreaterThan(0.89 * SPEED);
      expect(speed).toBeLessThan(1.11 * SPEED);
    }
  });
});

/** A motion with one unit that has stood at column 5 for a while. */
function standing(place = at(5)) {
  const motion = new Motion<string>();
  motion.receive(one(place), 10, 2000);
  motion.advance(2100);
  return motion;
}

test("before the first view nothing moves", () => {
  const motion = new Motion<string>();
  expect(motion.advance(100)).toBe(false);
  expect(motion.moving).toBe(false);
});

test("a unit glides from one hex to the next during one tick, and then stands", () => {
  const motion = standing();
  motion.receive(one(at(6)), 11, 2200);
  const x = hexCentre(5, 10).x;
  expect(motion.position("a").x).toBe(x);
  expect(motion.moving).toBe(true);
  // The view of tick 10 came at 2000 and is drawn DELAY later.
  expect(motion.advance(2000 + DELAY)).toBe(false);
  expect(motion.position("a").x).toBeCloseTo(x);
  motion.advance(2100 + DELAY);
  expect(motion.position("a").x).toBeCloseTo(x + HEX_WIDTH / 2);
  expect(motion.advance(2210 + DELAY)).toBe(true);
  expect(motion.position("a")).toEqual(hexCentre(6, 10));
  expect(motion.moving).toBe(false);
});

test("units that go the same way are told from others on the same hex", () => {
  const motion = new Motion<string>();
  const place = (column: number) => at(column);
  motion.receive(
    new Map([
      ["a", place(5)],
      ["b", place(5)],
      ["c", place(6)],
    ]),
    10,
    2000,
  );
  expect(motion.way("a")).toBe("");
  motion.receive(
    new Map([
      ["a", place(6)],
      ["b", place(6)],
      ["c", place(6)],
    ]),
    11,
    2200,
  );
  expect(motion.way("a")).toBe(motion.way("b"));
  expect(motion.way("a")).not.toBe("");
  expect(motion.way("c")).toBe("");
});

test("the shortest way may lead over the seam", () => {
  const motion = standing(at(MAP_COLUMNS - 1));
  motion.receive(one(at(0)), 11, 2200);
  motion.advance(2050 + DELAY);
  expect(motion.position("a").x).toBeCloseTo(WORLD_WIDTH - HEX_WIDTH / 4);
  motion.advance(2150 + DELAY);
  expect(motion.position("a").x).toBeCloseTo(HEX_WIDTH / 4);

  const back = standing(at(0));
  back.receive(one(at(MAP_COLUMNS - 1)), 11, 2200);
  back.advance(2150 + DELAY);
  expect(back.position("a").x).toBeCloseTo(WORLD_WIDTH - HEX_WIDTH / 4);
});

test("a new unit is there at once, and a removed one is gone at once", () => {
  const motion = standing();
  const before = one(at(6));
  motion.receive(before, 11, 2200);
  motion.receive(new Map([["b", at(9)]]), 12, 2400);
  expect(motion.position("b")).toEqual(hexCentre(9, 10));
  expect(motion.moving).toBe(false);
  expect(() => motion.position("a")).toThrow();
  // It does not glide from where it was, should it ever come back.
  motion.receive(before, 13, 2600);
  expect(motion.position("a")).toEqual(hexCentre(6, 10));
});

test("a jump over many hexes is no glide, and ends the one before", () => {
  const motion = standing();
  motion.receive(one(at(8)), 11, 2200);
  expect(motion.moving).toBe(true);
  motion.receive(one(at(12)), 12, 2400);
  expect(motion.moving).toBe(false);
  expect(motion.position("a")).toEqual(hexCentre(12, 10));
});

test.each([
  ["a fresh view", 11, true],
  ["a gap of more than a second", 16, false],
  ["a view of an earlier tick", 9, false],
])("nothing glides after %s", (_, tick, fresh) => {
  const motion = standing();
  motion.receive(one(at(6)), tick, 2200, fresh);
  expect(motion.moving).toBe(false);
  expect(motion.position("a")).toEqual(hexCentre(6, 10));
});

test("ticks that were caught up in one go are glided over", () => {
  const motion = standing();
  motion.receive(one(at(7)), 15, 3000);
  expect(motion.moving).toBe(true);
});

test("units stand still in the middle of their way while the view is out of date", () => {
  const motion = standing();
  motion.receive(one(at(6)), 11, 2200);
  motion.advance(2100 + DELAY);
  const before = motion.position("a");
  motion.hold();
  expect(motion.moving).toBe(false);
  expect(motion.advance(9000)).toBe(false);
  expect(motion.position("a")).toEqual(before);
  motion.receive(one(at(7)), 45, 9100, true);
  expect(motion.position("a")).toEqual(hexCentre(7, 10));
  motion.receive(one(at(8)), 46, 9300);
  motion.advance(9200 + DELAY);
  expect(motion.position("a").x).toBeCloseTo(hexCentre(7, 10).x + HEX_WIDTH / 2);
});

test("only the units that moved glide", () => {
  const motion = new Motion<string>();
  const stays = at(3);
  const units = (place: Place) =>
    new Map([
      ["a", place],
      ["b", stays],
    ]);
  motion.receive(units(at(5)), 10, 2000);
  motion.receive(units(at(6)), 11, 2200);
  motion.advance(2100 + DELAY);
  expect(motion.position("a").x).toBeGreaterThan(hexCentre(5, 10).x);
  expect(motion.position("b")).toEqual(hexCentre(3, 10));
});

test("a view that changes no place starts no glide", () => {
  const motion = standing();
  motion.receive(one(at(5)), 11, 2200);
  expect(motion.moving).toBe(false);
});

test("after the page was hidden, units are where they belong at once", () => {
  const motion = standing();
  // Views went on arriving, but no frame was drawn.
  for (let i = 1; i <= 300; i++) {
    motion.receive(one(at(5 + i)), 10 + i, 2000 + i * TICK);
  }
  motion.advance(2000 + 300 * TICK);
  const behind = hexCentre(305, 10).x - motion.position("a").x;
  expect(behind).toBeCloseTo((DELAY / TICK) * HEX_WIDTH);
});

test("a long stall is not made up for slowly", () => {
  const motion = standing();
  motion.receive(one(at(6)), 11, 2200);
  motion.receive(one(at(7)), 16, 2210);
  // The clock went on for longer than a view may be late.
  motion.advance(2220);
  motion.advance(5000);
  expect(motion.position("a")).toEqual(hexCentre(7, 10));
});

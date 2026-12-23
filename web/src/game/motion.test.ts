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

describe("along the steps that the server says", () => {
  const here = hexCentre(20, 10).x;
  const step = (column: number, fromTick: number, toTick: number) => ({
    ...at(column),
    fromTick,
    toTick,
  });
  const marcher = (column: number, on?: ReturnType<typeof step>) => ({ ...at(column), step: on });

  /** A motion that gets a view in each tick and draws 10 ms frames. Tick n is at the time n * TICK. */
  function watch() {
    const motion = new Motion<string>();
    let now = 0;
    return {
      motion,
      /** Draws up to a tick, then takes its view. Returns x in part of a hex from column 20. */
      view(tick: number, place: ReturnType<typeof marcher>, fresh = false) {
        this.until(tick * TICK);
        motion.receive(one(place), tick, tick * TICK, fresh);
      },
      until(time: number) {
        for (; now < time; now += 10) {
          motion.advance(now);
        }
        motion.advance(time);
      },
      get x() {
        return (motion.position("a").x - here) / HEX_WIDTH;
      },
    };
  }

  test("a unit glides for as long as the step takes, and on to the next one", () => {
    const seen = watch();
    const path: number[] = [];
    for (let tick = 10; tick <= 34; tick++) {
      const place =
        tick < 20
          ? marcher(20, step(21, 10, 20))
          : tick < 30
            ? marcher(21, step(22, 20, 30))
            : marcher(22);
      seen.view(tick, place);
      // Drawn two ticks behind, so this is where the unit was then.
      path.push(seen.x);
    }
    for (const [i, x] of path.entries()) {
      const drawn = 10 + i - 2;
      expect(x).toBeCloseTo(Math.min(2, Math.max(0, (drawn - 10) / 10)), 1);
    }
    expect(seen.motion.moving).toBe(false);
  });

  test("a late view does not take a unit beyond what the server has said", () => {
    const seen = watch();
    seen.view(10, marcher(20, step(21, 10, 30)));
    seen.view(11, marcher(20, step(21, 10, 30)));
    seen.until(20 * TICK);
    expect(seen.x).toBeCloseTo(1 / 20);
  });

  test("a unit that stops goes back to its hex, without a jump", () => {
    const seen = watch();
    for (let tick = 10; tick < 16; tick++) {
      seen.view(tick, marcher(20, step(21, 10, 20)));
    }
    seen.view(16, marcher(20));
    let last = seen.x;
    expect(last).toBeGreaterThan(0.2);
    for (let time = 16 * TICK; time <= 19 * TICK; time += 10) {
      seen.until(time);
      expect(Math.abs(seen.x - last)).toBeLessThan(0.1);
      last = seen.x;
    }
    expect(last).toBeCloseTo(0);
  });

  test("a new order turns a unit, and one that has not been drawn yet is dropped", () => {
    const seen = watch();
    seen.view(10, marcher(20));
    seen.view(11, marcher(20, step(21, 11, 21)));
    seen.view(12, marcher(20, step(19, 12, 22)));
    seen.until(30 * TICK);
    seen.view(13, marcher(20, step(19, 12, 22)));
    seen.until(100 * TICK);
    expect(seen.x).toBeLessThan(0);
  });

  test("an order that changes nothing about the step changes nothing", () => {
    const seen = watch();
    seen.view(10, marcher(20, step(21, 10, 20)));
    seen.view(11, marcher(20, step(21, 10, 20)));
    const way = seen.motion.way("a");
    seen.view(12, marcher(20, step(21, 10, 20)));
    expect(seen.motion.way("a")).toBe(way);
  });

  test("a step that is seen only halfway does not make the unit jump", () => {
    const seen = watch();
    seen.view(14, marcher(20));
    seen.view(15, marcher(20, step(21, 10, 20)));
    expect(seen.x).toBeCloseTo(0);
    seen.view(16, marcher(20, step(21, 10, 20)));
    seen.view(17, marcher(20, step(21, 10, 20)));
    expect(seen.x).toBeGreaterThan(0);
    expect(seen.x).toBeLessThan(0.5);
  });

  test("a unit that is elsewhere than its step led glides or jumps there", () => {
    const seen = watch();
    seen.view(10, marcher(20, step(21, 10, 30)));
    seen.view(13, marcher(20, step(21, 10, 30)));
    seen.view(14, marcher(19));
    seen.until(30 * TICK);
    expect(seen.x).toBeCloseTo(-1);
    seen.view(31, marcher(19, step(20, 31, 40)), true);
    seen.view(32, marcher(100));
    expect(seen.x).toBeCloseTo(80);
  });

  test("a step that was over before the unit stopped needs no way back", () => {
    const seen = watch();
    seen.view(10, marcher(20, step(21, 8, 10)));
    seen.view(11, marcher(20, step(21, 8, 10)));
    seen.view(12, marcher(20));
    seen.until(30 * TICK);
    expect(seen.x).toBeCloseTo(0);
  });
});

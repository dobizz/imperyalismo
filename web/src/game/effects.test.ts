import { describe, expect, test } from "vitest";
import {
  EFFECTS,
  type Effect,
  EffectPool,
  LIFE,
  type Look,
  lookAt,
  MOST,
  STILL_LIFE,
} from "./effects";

const live = (pool: EffectPool) => pool.all.filter(({ active }) => active);
const lookOf = (effect: Effect, now: number): Look => {
  const look = { x: 0, y: 0, size: 0, alpha: 0 };
  lookAt(effect, now, look);
  return look;
};

test.each(EFFECTS)(
  "there are only so many marks of the kind %s, and the rest is left out",
  (kind) => {
    const pool = new EffectPool();
    const before = [...pool.all];
    const shown = Array.from({ length: MOST[kind] + 50 }, (_, i) =>
      pool.start(kind, { x: 10 * i, y: 0 }, 40, 0, 0, false),
    );
    expect(shown.filter(Boolean)).toHaveLength(MOST[kind]);
    expect(live(pool)).toHaveLength(MOST[kind]);
    // The same objects as at the start, and room for the other kinds.
    expect(pool.all.every((effect, i) => effect === before[i])).toBe(true);
    for (const other of EFFECTS.filter((one) => one !== kind)) {
      expect(pool.start(other, { x: 0, y: 0 }, 40, 0, 0, false)).toBe(true);
    }
  },
);

test("a place has a mark only once, and the mark does not start again", () => {
  const pool = new EffectPool();
  const at = { x: 5, y: 5 };
  expect(pool.start("damage", at, 40, 0, 0, false)).toBe(true);
  expect(pool.start("damage", at, 40, 0, 300, false)).toBe(true);
  expect(live(pool)).toMatchObject([{ start: 0, end: LIFE.damage }]);
  // Another direction, place or kind is something else.
  pool.start("attack", at, 40, 0, 300, false);
  pool.start("attack", at, 40, 1, 300, false);
  pool.start("damage", { x: 5, y: 9 }, 40, 0, 300, false);
  expect(live(pool)).toHaveLength(4);
});

describe("without motion", () => {
  test("a mark stays as it is, and stays on while the fight goes on", () => {
    const pool = new EffectPool();
    const at = { x: 5, y: 5 };
    for (const now of [0, 1000, 2000]) {
      pool.start("damage", at, 40, 0, now, true);
    }
    const [effect] = live(pool) as [Effect];
    expect(live(pool)).toHaveLength(1);
    expect(effect).toMatchObject({ start: 0, end: 2000 + STILL_LIFE });
    for (const now of [0, 700, 3000]) {
      expect(lookOf(effect, now)).toEqual({ x: 5, y: 5, size: 40, alpha: 1 });
    }
    // Longer than a round, or it would blink.
    expect(STILL_LIFE).toBeGreaterThan(1000);
  });
});

test("nothing flashes more than three times a second", () => {
  for (const kind of EFFECTS) {
    expect(1000 / LIFE[kind]).toBeLessThan(3);
  }
});

test("each mark moves a little and fades", () => {
  const looks = (kind: (typeof EFFECTS)[number], angle = 0) => {
    const pool = new EffectPool();
    pool.start(kind, { x: 100, y: 100 }, 40, angle, 1000, false);
    const [effect] = live(pool) as [Effect];
    return [0, 0.5, 1].map((part) => lookOf(effect, 1000 + part * LIFE[kind])) as [
      Look,
      Look,
      Look,
    ];
  };
  for (const kind of EFFECTS) {
    const all = looks(kind);
    expect(all.map(({ alpha }) => alpha)).toEqual([1, 1, 0]);
    for (const { x, y, size } of all) {
      expect(Math.hypot(x - 100, y - 100)).toBeLessThanOrEqual(5);
      expect(size).toBeLessThanOrEqual(40);
    }
  }
  // An attack goes towards its target, here to the south.
  const [first, , last] = looks("attack", Math.PI / 2);
  expect(first.y).toBeLessThan(100);
  expect(last.y).toBeGreaterThan(100);
  expect(last.x).toBeCloseTo(100);
});

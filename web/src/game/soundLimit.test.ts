import { expect, test } from "vitest";
import { SoundLimit } from "./soundLimit";

test("keeps a gap between two sounds of a kind", () => {
  const limit = new SoundLimit({ shot: 500, hit: 100 }, 10);
  expect(limit.take("shot", 0)).toBe(true);
  expect(limit.take("shot", 499)).toBe(false);
  expect(limit.take("hit", 499)).toBe(true);
  // The one that was refused does not count.
  expect(limit.take("shot", 500)).toBe(true);
});

test("never plays more than so many at once", () => {
  const limit = new SoundLimit({ shot: 0 }, 2);
  expect([0, 1, 2].map((now) => limit.take("shot", now))).toEqual([true, true, false]);
  limit.release();
  expect([3, 4].map((now) => limit.take("shot", now))).toEqual([true, false]);
});

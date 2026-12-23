import { expect, test } from "vitest";
import { nationColours, tint } from "./heraldry";

test("a nation has the colour of its seat, and a neutral one without a seat", () => {
  const colour = nationColours({ gules: "#c0392b", azure: "#2559a7" });
  expect(colour(1)).toEqual([0xc0, 0x39, 0x2b]);
  expect(tint(colour(2))).toBe(0x2559a7);
  expect(colour(17)).toEqual(colour(18));
  expect(colour(17)).not.toEqual(colour(1));
});

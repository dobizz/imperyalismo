import { expect, test } from "vitest";
import { HERALDIC_COLOURS } from "../../scripts/assets/sprites";
import { SEATS, seatLetter } from "./heraldry";
import { mostAlike } from "./testColours";

/** Two colours that lie side by side can be told apart from about 2 on. Borders and shields are small and lie apart. */
const LEAST = 9;

test("black and white are 100 apart, and equal colours 0", () => {
  expect(mostAlike({ a: "#000000", b: "#ffffff" }, "full").distance).toBeCloseTo(100, 1);
  expect(mostAlike({ a: "#a72d26", b: "#a72d26" }, "tritanopia").distance).toBe(0);
});

test("red and green look alike without the cones for one of them, and not in full sight", () => {
  const colours = { red: "#c0392b", green: "#6d6a1c" };
  expect(mostAlike(colours, "full").distance).toBeGreaterThan(15);
  expect(mostAlike(colours, "deuteranopia").distance).toBeLessThan(8);
});

test.each(["full", "protanopia", "deuteranopia", "tritanopia"] as const)(
  "the 16 colours of nations can be told apart with %s",
  (sight) => {
    expect(Object.keys(HERALDIC_COLOURS)).toHaveLength(SEATS);
    const { pair, distance } = mostAlike(HERALDIC_COLOURS, sight);
    expect(distance, pair).toBeGreaterThanOrEqual(LEAST);
  },
);

// 16 greys cannot be told apart, and a map is also printed or looked at in the sun.
test("each seat has a letter of its own, because its colour is not enough in grey", () => {
  expect(mostAlike(HERALDIC_COLOURS, "grey").distance).toBeLessThan(LEAST);
  const letters = Array.from({ length: SEATS }, (_, i) => seatLetter(i + 1));
  expect(new Set(letters).size).toBe(SEATS);
  expect([letters[0], letters.at(-1)]).toEqual(["A", "P"]);
  expect([seatLetter(0), seatLetter(SEATS + 1)]).toEqual([undefined, undefined]);
});

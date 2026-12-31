import { expect, test } from "vitest";
import { rest, strays, textsIn } from "./testTexts";

const words = new Set(["over", "alone", "each"]);

test("a text that was put together with a word of the source is found", () => {
  const known = new Set(["Sold", "Sold out", "5 ducats"]);
  expect(rest("Sold out", known)).toBe("");
  expect(rest("Sold out over 5 ducats", known)).toBe("| over |");
  expect(strays("| over |", words)).toEqual(["over"]);
  expect(strays("Mali alone", words)).toEqual(["alone"]);
  // Content that only holds the letters.
  expect(strays("Dover, peach", words)).toEqual([]);
});

test("everything that a player can read or hear is looked at", () => {
  const box = document.createElement("div");
  box.innerHTML =
    '<p title="a">b<img alt="c"></p><input placeholder="d" aria-label="e"><code>f</code>';
  expect([...textsIn(box)].filter(Boolean)).toEqual(["a", "b", "c", "e", "d"]);
});

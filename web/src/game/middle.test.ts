import { expect, test } from "vitest";
import { hexCentre, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "./hex";
import { middleHex } from "./middle";
import { hexIndex } from "./worldMap";

const { x, y } = hexCentre(10, 20);
const at = { x: x / WORLD_WIDTH, y: (y - WORLD_TOP) / WORLD_HEIGHT };

test("finds the hex in the middle of what is on the screen", () => {
  expect(middleHex([])).toBeUndefined();
  const box = { left: at.x - 0.02, top: at.y - 0.1, width: 0.04, height: 0.2 };
  expect(middleHex([box])).toBe(hexIndex(10, 20));
});

test("over the seam of the world the two parts are one", () => {
  const box = { top: at.y - 0.1, height: 0.2 };
  const areas = [
    { ...box, left: 1 - 0.05, width: 0.05 },
    { ...box, left: 0, width: 0.05 + 2 * at.x },
  ];
  expect(middleHex(areas)).toBe(hexIndex(10, 20));
});

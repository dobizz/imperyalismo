import { expect, test } from "vitest";
import {
  DIRECTIONS,
  EAST,
  HEX_WIDTH,
  hexCentre,
  hexIndexAt,
  neighbour,
  SOUTH_EAST,
  SOUTH_WEST,
  shortWay,
  WORLD_BOTTOM,
  WORLD_TOP,
  WORLD_WIDTH,
} from "./hex";
import { hexIndex, MAP_COLUMNS, MAP_ROWS } from "./worldMap";

test("odd rows sit half a hex further east", () => {
  expect(hexCentre(0, 0).x).toBe(HEX_WIDTH / 2);
  expect(hexCentre(0, 1).x).toBe(HEX_WIDTH);
  expect(hexCentre(0, 2).x).toBe(HEX_WIDTH / 2);
});

// The same steps as in server/internal/sim/world.
test.each([
  [4, 2, EAST, [5, 2]],
  [4, 2, SOUTH_EAST, [4, 3]],
  [4, 2, SOUTH_WEST, [3, 3]],
  [4, 3, EAST, [5, 3]],
  [4, 3, SOUTH_EAST, [5, 4]],
  [4, 3, SOUTH_WEST, [4, 4]],
] as const)("the neighbour of %i, %i at angle %f", (col, row, angle, expected) => {
  expect(neighbour(col, row, angle)).toEqual(expected);
});

test("every neighbour is one hex away, in its direction", () => {
  for (const row of [6, 7]) {
    for (const angle of DIRECTIONS) {
      const from = hexCentre(9, row);
      const to = hexCentre(...neighbour(9, row, angle));
      expect(to.x - from.x).toBeCloseTo(Math.cos(angle) * HEX_WIDTH);
      expect(to.y - from.y).toBeCloseTo(Math.sin(angle) * HEX_WIDTH);
    }
  }
});

test("finds the hex around any place in it", () => {
  for (const [col, row] of [
    [0, 0],
    [17, 8],
    [17, 9],
    [MAP_COLUMNS - 1, MAP_ROWS - 1],
  ] as const) {
    const { x, y } = hexCentre(col, row);
    for (const [dx, dy] of [
      [0, 0],
      [31, 0],
      [-31, 0],
      [0, 36],
      [0, -36],
      [30, 17],
    ] as const) {
      expect(hexIndexAt(x + dx, y + dy)).toBe(hexIndex(col, row));
    }
  }
});

test("finds hexes across the seam and at the edges", () => {
  // The last hex of an odd row covers the start of the map.
  const { y } = hexCentre(0, 1);
  expect(hexIndexAt(1, y)).toBe(hexIndex(MAP_COLUMNS - 1, 1));
  expect(hexIndexAt(WORLD_WIDTH + 1, y)).toBe(hexIndex(MAP_COLUMNS - 1, 1));
  expect(hexIndexAt(HEX_WIDTH / 2, WORLD_TOP)).toBe(0);
  expect(hexIndexAt(HEX_WIDTH, WORLD_BOTTOM)).toBe(hexIndex(0, MAP_ROWS - 1));
});

test("the short way leads over the seam if that is nearer", () => {
  expect(shortWay(10, 50)).toBe(40);
  expect(shortWay(50, 10)).toBe(-40);
  expect(shortWay(WORLD_WIDTH - 10, 30)).toBe(40);
  expect(shortWay(30, WORLD_WIDTH - 10)).toBe(-40);
});

import { expect, test } from "vitest";
import { distance, findPath, neighbours } from "./path";
import shared from "./pathCases.json";
import { hexIndex, MAP_COLUMNS, MAP_ROWS } from "./worldMap";

test("finds the ways that the server finds", () => {
  for (const [n, { sea, from, to, fill, hexes, path }] of shared.cases.entries()) {
    const terrain = new Map(hexes.map(([index, kind]) => [index, kind]));
    const costs = sea ? shared.sea_costs : shared.land_costs;
    const found = findPath(from, to, (index) => terrain.get(index) ?? fill, costs);
    expect(found ?? null, `case ${n}`).toEqual(path);
  }
});

test("knows the hexes around one, also over the seam and at the poles", () => {
  expect(neighbours(hexIndex(5, 4))).toEqual(
    [
      [6, 4],
      [5, 3],
      [4, 3],
      [4, 4],
      [4, 5],
      [5, 5],
    ].map(([col, row]) => hexIndex(col as number, row as number)),
  );
  expect(neighbours(hexIndex(0, 0))).toHaveLength(4);
  expect(neighbours(hexIndex(0, 0))).toContain(hexIndex(MAP_COLUMNS - 1, 0));
  expect(neighbours(hexIndex(3, MAP_ROWS - 1))).toHaveLength(4);
});

test("counts steps the short way round", () => {
  expect(distance(hexIndex(1, 10), hexIndex(MAP_COLUMNS - 1, 10))).toBe(2);
  expect(distance(hexIndex(1, 10), hexIndex(1, 14))).toBe(4);
});

test("bars a terrain without a cost", () => {
  expect(findPath(0, 1, () => 99, [1])).toBeUndefined();
});

test("finds no way onto an island", () => {
  const goal = hexIndex(5, 5);
  const around = new Set(neighbours(goal));
  // Only a patch of the map can be walked, so that the search ends soon.
  const terrainAt = (index: number) => (!around.has(index) && distance(index, goal) < 4 ? 1 : 0);
  expect(findPath(hexIndex(3, 5), goal, terrainAt, [0, 1])).toBeUndefined();
});

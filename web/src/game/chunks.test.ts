import { describe, expect, test } from "vitest";
import {
  CHUNK_COLUMNS,
  CHUNK_COUNT,
  CHUNK_ROWS,
  changes,
  chunkBorders,
  chunkBox,
  chunkFog,
  chunkFrontiers,
  chunkTiles,
} from "./chunks";
import { EAST, HEX_HEIGHT, HEX_WIDTH, hexCentre, SOUTH_EAST, SOUTH_WEST } from "./hex";
import { plainMap } from "./testMap";
import { hexIndex, type KnownMap, MAP_COLUMNS, MAP_ROWS, TERRAINS } from "./worldMap";

const ACROSS = MAP_COLUMNS / CHUNK_COLUMNS;

test("the chunks hold each hex once, inside their boxes", () => {
  const map = plainMap("ocean");
  const places = new Set<string>();
  for (let chunk = 0; chunk < CHUNK_COUNT; chunk++) {
    const box = chunkBox(chunk);
    for (const { x, y, terrain } of chunkTiles(map, chunk)) {
      expect(TERRAINS[terrain]).toBe("ocean");
      places.add(`${x},${y}`);
      if (
        x - HEX_WIDTH / 2 < box.left ||
        x + HEX_WIDTH / 2 > box.left + box.width ||
        y - HEX_HEIGHT / 2 < box.top ||
        y + HEX_HEIGHT / 2 > box.top + box.height
      ) {
        throw new Error(`the hex at ${x}, ${y} is outside chunk ${chunk}`);
      }
    }
  }
  expect(places.size).toBe(MAP_COLUMNS * MAP_ROWS);
});

describe("borders", () => {
  test("lie on the sides between two provinces, once each", () => {
    const map = plainMap("plains");
    map.province.fill(0);
    map.province[hexIndex(5, 4)] = 1;
    const centre = hexCentre(5, 4);
    const borders = chunkBorders(map, 0);
    // Around one hex: three sides of its own, and three that belong to other hexes.
    expect(borders).toHaveLength(6);
    for (const { x, y } of borders) {
      expect(Math.hypot(x - centre.x, y - centre.y)).toBeCloseTo(HEX_WIDTH / 2);
    }
    expect(borders.map(({ angle }) => angle).sort()).toEqual(
      [EAST, EAST, SOUTH_EAST, SOUTH_EAST, SOUTH_WEST, SOUTH_WEST].sort(),
    );
  });

  test("do not appear next to the sea or an unknown hex", () => {
    const map = plainMap("unknown");
    map.province[hexIndex(5, 4)] = 1;
    expect(chunkBorders(map, 0)).toEqual([]);
  });

  test("cross the seam and stop at the southern edge", () => {
    const map = plainMap("plains");
    const last = MAP_ROWS - 1;
    map.province[hexIndex(MAP_COLUMNS - 1, last)] = 1;
    map.province[hexIndex(0, last)] = 2;
    expect(chunkBorders(map, CHUNK_COUNT - 1)).toHaveLength(1);
    expect(chunkBorders(map, CHUNK_COUNT - ACROSS)).toHaveLength(0);
  });
});

describe("frontiers", () => {
  test("lie just inside the land of each owner, on both sides", () => {
    const map = plainMap("plains");
    map.owner.fill(2);
    map.owner[hexIndex(5, 4)] = 1;
    const centre = hexCentre(5, 4);
    const inside = (owner: number) =>
      chunkFrontiers(map, 0)
        .filter((frontier) => frontier.owner === owner)
        .map(({ x, y }) => Math.hypot(x - centre.x, y - centre.y));
    expect(inside(1)).toHaveLength(6);
    expect(inside(2)).toHaveLength(6);
    expect(Math.max(...inside(1))).toBeLessThan(HEX_WIDTH / 2);
    expect(Math.min(...inside(2))).toBeGreaterThan(HEX_WIDTH / 2);
  });

  test("nobody's land has none, and nothing is said about the unknown", () => {
    const map = plainMap("plains");
    map.owner[hexIndex(5, 4)] = 1;
    expect(chunkFrontiers(map, 0).map(({ owner }) => owner)).toEqual([1, 1, 1, 1, 1, 1]);
    map.terrain[hexIndex(4, 4)] = 0;
    map.terrain[hexIndex(6, 4)] = 0;
    expect(chunkFrontiers(map, 0)).toHaveLength(4);
  });
});

test("fog covers what is known and not visible", () => {
  const map = plainMap("plains");
  map.visible[hexIndex(3, 2)] = 0;
  map.visible[hexIndex(4, 2)] = 0;
  map.terrain[hexIndex(4, 2)] = 0;
  expect(chunkFog(map, 0)).toEqual([hexCentre(3, 2)]);
  expect(chunkFog(map, 1)).toEqual([]);
});

describe("changes", () => {
  const changed = (before: KnownMap, after: KnownMap) =>
    [...changes(before, after).land].sort((a, b) => a - b);

  test("the same map changes nothing", () => {
    const nothing = { land: new Set(), fog: new Set() };
    expect(changes(plainMap("ocean"), plainMap("ocean"))).toEqual(nothing);
  });

  test("a hex in the first row has nothing to its north", () => {
    const after = plainMap("ocean");
    after.terrain[hexIndex(5, 0)] = 1;
    expect(changed(plainMap("ocean"), after)).toEqual([0]);
  });

  test("a hex that is out of sight changes only the fog", () => {
    const after = plainMap("plains");
    after.visible[hexIndex(20, 40)] = 0;
    after.visible[hexIndex(20, 42)] = 0;
    const found = changes(plainMap("plains"), after);
    expect(found).toEqual({ land: new Set(), fog: new Set([2 * ACROSS + 1]), rows: [40, 42] });
  });

  test("another owner changes the frontier", () => {
    const after = plainMap("plains");
    after.owner[hexIndex(5, 5)] = 1;
    expect(changes(plainMap("plains"), after)).toEqual({
      ...{ land: new Set([0]), fog: new Set(), rows: [5, 5] },
    });
  });

  test("a revealed hex changes its chunk", () => {
    const after = plainMap("unknown");
    after.terrain[hexIndex(5, 5)] = 1;
    expect(changed(plainMap("unknown"), after)).toEqual([0]);
  });

  test("a hex at the corner of a chunk also changes the chunks that own its borders", () => {
    const after = plainMap("plains");
    after.province[hexIndex(CHUNK_COLUMNS, CHUNK_ROWS + 1)] = 1;
    expect(changed(plainMap("plains"), after)).toEqual([ACROSS, ACROSS + 1]);
    const top = plainMap("plains");
    top.province[hexIndex(0, CHUNK_ROWS * 2)] = 1;
    expect(changed(plainMap("plains"), top)).toEqual([
      ACROSS,
      2 * ACROSS - 1,
      2 * ACROSS,
      3 * ACROSS - 1,
    ]);
  });
});

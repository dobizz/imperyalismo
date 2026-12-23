import { describe, expect, test } from "vitest";
import {
  CHUNK_COLUMNS,
  CHUNK_COUNT,
  CHUNK_ROWS,
  changedChunks,
  chunkBorders,
  chunkBox,
  chunkTiles,
} from "./chunks";
import { EAST, HEX_HEIGHT, HEX_WIDTH, hexCentre, SOUTH_EAST, SOUTH_WEST } from "./hex";
import { plainMap } from "./testMap";
import { hexIndex, MAP_COLUMNS, MAP_ROWS, TERRAINS } from "./worldMap";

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

describe("changes", () => {
  test("the first map is new everywhere, and the same map nowhere", () => {
    const map = plainMap("ocean");
    expect(changedChunks(undefined, map)).toHaveLength(CHUNK_COUNT);
    expect(changedChunks(map, plainMap("ocean"))).toEqual([]);
  });

  test("a revealed hex changes its chunk", () => {
    const after = plainMap("unknown");
    after.terrain[hexIndex(5, 5)] = 1;
    expect(changedChunks(plainMap("unknown"), after)).toEqual([0]);
  });

  test("a hex at the corner of a chunk also changes the chunks that own its borders", () => {
    const after = plainMap("plains");
    after.province[hexIndex(CHUNK_COLUMNS, CHUNK_ROWS + 1)] = 1;
    expect(changedChunks(plainMap("plains"), after)).toEqual([ACROSS, ACROSS + 1]);
    const top = plainMap("plains");
    top.province[hexIndex(0, CHUNK_ROWS * 2)] = 1;
    expect(changedChunks(plainMap("plains"), top)).toEqual([
      ACROSS,
      2 * ACROSS - 1,
      2 * ACROSS,
      3 * ACROSS - 1,
    ]);
  });
});

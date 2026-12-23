import { expect, test } from "vitest";
import {
  type ClientMap,
  decodeMap,
  hexIndex,
  MAP_COLUMNS,
  MAP_ROWS,
  NO_PROVINCE,
  TERRAIN_LETTERS,
  TERRAINS,
  UNKNOWN,
} from "./worldMap";

function file(firstRow: string, firstProvinces: string, towns: ClientMap["towns"] = []): ClientMap {
  const ocean = "o".repeat(MAP_COLUMNS);
  return {
    terrain: [firstRow.padEnd(MAP_COLUMNS, "o"), ...new Array(MAP_ROWS - 1).fill(ocean)],
    provinces: [firstProvinces, ...new Array(MAP_ROWS - 1).fill(`:${MAP_COLUMNS}`)],
    towns,
  };
}

test("every terrain has a letter", () => {
  expect(TERRAIN_LETTERS).toHaveLength(TERRAINS.length);
});

test("columns wrap around the map", () => {
  expect(hexIndex(-1, 2)).toBe(3 * MAP_COLUMNS - 1);
  expect(hexIndex(MAP_COLUMNS, 2)).toBe(2 * MAP_COLUMNS);
});

test("reads terrain, provinces and towns", () => {
  const town = { name: "Old (New)", row: 0, col: 1 };
  const map = decodeMap(file("paf", "0:2,1:1,:357", [town]));
  expect([...map.terrain.slice(0, 4)].map((i) => TERRAINS[i])).toEqual([
    "plains",
    "farmland",
    "forest",
    "ocean",
  ]);
  expect([...map.province.slice(0, 4)]).toEqual([0, 0, 1, NO_PROVINCE]);
  expect(map.towns).toEqual([town]);
});

test("an unknown hex reveals no province and no town", () => {
  const towns = [
    { name: "Hidden", row: 0, col: 1 },
    { name: "Known", row: 0, col: 2 },
  ];
  const map = decodeMap(file("p?p", "0:3,:357", towns));
  expect(map.terrain[1]).toBe(UNKNOWN);
  expect([...map.province.slice(0, 3)]).toEqual([0, NO_PROVINCE, 0]);
  expect(map.towns).toEqual([towns[1]]);
});

test.each([
  ["a missing row", { ...file("", ":360"), terrain: ["o"] }],
  ["a short run of provinces", file("", ":359")],
  ["an unknown letter", file("x", ":360")],
])("refuses a file with %s", (_, damaged) => {
  expect(() => decodeMap(damaged)).toThrow("the map file is damaged");
});

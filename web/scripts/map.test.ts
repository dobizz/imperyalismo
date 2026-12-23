// @vitest-environment node
import { readFileSync } from "node:fs";
import { join } from "node:path";
import { describe, expect, test } from "vitest";
import { decodeMap, hexIndex, NO_PROVINCE, TERRAINS } from "../src/game/worldMap.ts";
import { clientMap, encodeClientMap } from "./map/client-map.ts";

const read = (path: string) => readFileSync(join(import.meta.dirname, "../..", path), "utf8");
const land = read("content/map/land.yaml");
const sea = read("content/map/sea.yaml");

describe("the client's map file", () => {
  const text = read("web/public/assets/map/world.json");

  test("is up to date with content/map", () => {
    expect(encodeClientMap(clientMap(land, sea)) === text, "run `make map`").toBe(true);
  });

  test("holds only public geography", () => {
    const file = JSON.parse(text);
    expect(Object.keys(file)).toEqual(["terrain", "provinces", "towns"]);
    for (const town of file.towns) {
      expect(Object.keys(town)).toEqual(["name", "row", "col"]);
    }
  });

  test("puts every town in its own province, and no province at sea", () => {
    const map = decodeMap(JSON.parse(text));
    expect(map.towns.length).toBeGreaterThan(400);
    for (const [index, { row, col }] of map.towns.entries()) {
      expect(map.province[hexIndex(col, row)]).toBe(index);
    }
    for (const [index, kind] of map.terrain.entries()) {
      const atSea = TERRAINS[kind] === "coast" || TERRAINS[kind] === "ocean";
      if (atSea !== (map.province[index] === NO_PROVINCE)) {
        throw new Error(`hex ${index} is ${TERRAINS[kind]} in province ${map.province[index]}`);
      }
    }
  });
});

describe("clientMap refuses", () => {
  test("a line that it does not know", () => {
    expect(() => clientMap(land, `${sea}  owner: someone\n`)).toThrow("unexpected line");
  });
  test("a hex without terrain", () => {
    expect(() => clientMap(sea)).toThrow("no terrain at row");
  });
  test("a hex that is there twice", () => {
    expect(() => clientMap(sea, sea)).toThrow("bad or repeated hex");
  });
  test("a letter that is no terrain", () => {
    expect(() => clientMap("    - {row: 0, col: 0, terrain: z}")).toThrow("bad or repeated hex");
  });
});

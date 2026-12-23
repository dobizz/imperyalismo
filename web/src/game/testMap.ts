// Maps for tests.
import { type KnownMap, MAP_COLUMNS, MAP_ROWS, NO_OWNER, NO_PROVINCE, TERRAINS } from "./worldMap";

/** A map of one terrain that is all visible, without provinces or towns. */
export function plainMap(terrain: (typeof TERRAINS)[number]): KnownMap {
  const size = MAP_COLUMNS * MAP_ROWS;
  return {
    terrain: new Uint8Array(size).fill(TERRAINS.indexOf(terrain)),
    province: new Int16Array(size).fill(NO_PROVINCE),
    owner: new Uint8Array(size).fill(NO_OWNER),
    visible: new Uint8Array(size).fill(Number(terrain !== "unknown")),
    towns: [],
  };
}

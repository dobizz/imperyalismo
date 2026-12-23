// The map is drawn in chunks, so that only those on the screen are drawn, and only those with a
// change are built again.
import type { Box } from "./camera";
import {
  DIRECTIONS,
  HEX_HEIGHT,
  HEX_WIDTH,
  hexCentre,
  neighbour,
  type Point,
  ROW_STEP,
} from "./hex";
import {
  hexIndex,
  isFogged,
  type KnownMap,
  MAP_COLUMNS,
  MAP_ROWS,
  NO_OWNER,
  NO_PROVINCE,
  UNKNOWN,
} from "./worldMap";

export const CHUNK_COLUMNS = 15;
export const CHUNK_ROWS = 15;
const ACROSS = MAP_COLUMNS / CHUNK_COLUMNS;
export const CHUNK_COUNT = (ACROSS * MAP_ROWS) / CHUNK_ROWS;

export interface Tile extends Point {
  /** An index of TERRAINS. */
  terrain: number;
}

export interface Border extends Point {
  /** The direction across the border, as an angle from the east. */
  angle: number;
}

/** A line just inside the land of a nation, where the land of another or of nobody begins. */
export interface Frontier extends Border {
  /** The number of the nation. */
  owner: number;
}

/** How far a frontier lies inside its hex. The border of the province is on the side itself. */
export const FRONTIER_INSET = 4;

/** Calls back for each hex of a chunk, in rows from the north. */
function forEachHex(chunk: number, visit: (col: number, row: number) => void): void {
  const firstCol = (chunk % ACROSS) * CHUNK_COLUMNS;
  const firstRow = Math.floor(chunk / ACROSS) * CHUNK_ROWS;
  for (let row = firstRow; row < firstRow + CHUNK_ROWS; row++) {
    for (let col = firstCol; col < firstCol + CHUNK_COLUMNS; col++) {
      visit(col, row);
    }
  }
}

/** The area that the tiles and borders of a chunk may cover. */
export function chunkBox(chunk: number): Box {
  // Frontiers also lie in the hexes next to the chunk.
  const margin = 8;
  return {
    left: (chunk % ACROSS) * CHUNK_COLUMNS * HEX_WIDTH - margin,
    top: Math.floor(chunk / ACROSS) * CHUNK_ROWS * ROW_STEP - margin,
    width: (CHUNK_COLUMNS + 0.5) * HEX_WIDTH + 2 * margin,
    height: (CHUNK_ROWS - 1) * ROW_STEP + HEX_HEIGHT + 2 * margin,
  };
}

export function chunkTiles(map: KnownMap, chunk: number): Tile[] {
  const tiles: Tile[] = [];
  forEachHex(chunk, (col, row) => {
    tiles.push({ ...hexCentre(col, row), terrain: map.terrain[hexIndex(col, row)] as number });
  });
  return tiles;
}

/** The places of the known hexes that are not visible now. */
export function chunkFog(map: KnownMap, chunk: number): Point[] {
  const places: Point[] = [];
  forEachHex(chunk, (col, row) => {
    if (isFogged(map, hexIndex(col, row))) {
      places.push(hexCentre(col, row));
    }
  });
  return places;
}

/** Calls back for each side between two hexes that a chunk owns: the hex north or west of it does. */
function forEachSide(
  chunk: number,
  visit: (hex: number, other: number, angle: number, centre: Point) => void,
): void {
  forEachHex(chunk, (col, row) => {
    const centre = hexCentre(col, row);
    for (const angle of DIRECTIONS) {
      const [nextCol, nextRow] = neighbour(col, row, angle);
      if (nextRow < MAP_ROWS) {
        visit(hexIndex(col, row), hexIndex(nextCol, nextRow), angle, centre);
      }
    }
  });
}

const along = ({ x, y }: Point, angle: number, distance: number) => ({
  x: x + Math.cos(angle) * distance,
  y: y + Math.sin(angle) * distance,
  angle,
});

/** The sides between two known land provinces. */
export function chunkBorders(map: KnownMap, chunk: number): Border[] {
  const borders: Border[] = [];
  forEachSide(chunk, (hex, other, angle, centre) => {
    const own = map.province[hex];
    const next = map.province[other];
    if (own !== next && own !== NO_PROVINCE && next !== NO_PROVINCE) {
      borders.push(along(centre, angle, HEX_WIDTH / 2));
    }
  });
  return borders;
}

/** The edges of the land of each nation, as far as the hexes on both sides are known. */
export function chunkFrontiers(map: KnownMap, chunk: number): Frontier[] {
  const frontiers: Frontier[] = [];
  forEachSide(chunk, (hex, other, angle, centre) => {
    const own = map.owner[hex] as number;
    const next = map.owner[other] as number;
    if (own === next || map.terrain[hex] === UNKNOWN || map.terrain[other] === UNKNOWN) {
      return;
    }
    if (own !== NO_OWNER) {
      frontiers.push({ ...along(centre, angle, HEX_WIDTH / 2 - FRONTIER_INSET), owner: own });
    }
    if (next !== NO_OWNER) {
      frontiers.push({ ...along(centre, angle, HEX_WIDTH / 2 + FRONTIER_INSET), owner: next });
    }
  });
  return frontiers;
}

/** What looks different in one map than in another. */
export interface MapChanges {
  /** The chunks with other tiles, borders or frontiers. */
  land: ReadonlySet<number>;
  /** The chunks with other fog. */
  fog: ReadonlySet<number>;
  /** The first and last row with a change, if there is one. */
  rows?: readonly [first: number, last: number];
}

const chunkOf = (col: number, row: number) =>
  Math.floor(row / CHUNK_ROWS) * ACROSS +
  Math.floor(((col + MAP_COLUMNS) % MAP_COLUMNS) / CHUNK_COLUMNS);

/** Compares two maps. It runs up to five times a second, so it looks closely only at changed hexes. */
export function changes(before: KnownMap, after: KnownMap): MapChanges {
  const land = new Set<number>();
  const fog = new Set<number>();
  let first = MAP_ROWS;
  let last = -1;
  for (let index = 0; index < after.terrain.length; index++) {
    const landChanged =
      before.terrain[index] !== after.terrain[index] ||
      before.province[index] !== after.province[index] ||
      before.owner[index] !== after.owner[index];
    if (!landChanged && before.visible[index] === after.visible[index]) {
      continue;
    }
    const row = Math.floor(index / MAP_COLUMNS);
    const col = index % MAP_COLUMNS;
    first = Math.min(first, row);
    last = row;
    if (isFogged(before, index) !== isFogged(after, index)) {
      fog.add(chunkOf(col, row));
    }
    if (landChanged) {
      // The hexes to the west and north own the sides that they share with this one.
      land.add(chunkOf(col, row)).add(chunkOf(col - 1, row));
      if (row > 0) {
        land.add(chunkOf(col + (row % 2), row - 1)).add(chunkOf(col + (row % 2) - 1, row - 1));
      }
    }
  }
  return last < 0 ? { land, fog } : { land, fog, rows: [first, last] };
}

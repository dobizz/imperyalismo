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
import { hexIndex, type KnownMap, MAP_COLUMNS, MAP_ROWS, NO_PROVINCE } from "./worldMap";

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
  const margin = 4;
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

/** The sides between two known land provinces. The hex north or west of a side owns it. */
export function chunkBorders(map: KnownMap, chunk: number): Border[] {
  const borders: Border[] = [];
  forEachHex(chunk, (col, row) => {
    const own = map.province[hexIndex(col, row)];
    if (own === NO_PROVINCE) {
      return;
    }
    const centre = hexCentre(col, row);
    for (const angle of DIRECTIONS) {
      const [nextCol, nextRow] = neighbour(col, row, angle);
      const other = nextRow < MAP_ROWS ? map.province[hexIndex(nextCol, nextRow)] : NO_PROVINCE;
      if (other !== NO_PROVINCE && other !== own) {
        borders.push({
          x: centre.x + (Math.cos(angle) * HEX_WIDTH) / 2,
          y: centre.y + (Math.sin(angle) * HEX_WIDTH) / 2,
          angle,
        });
      }
    }
  });
  return borders;
}

/** The chunks that look different in the second map. Without a first map that is all of them. */
export function changedChunks(before: KnownMap | undefined, after: KnownMap): number[] {
  const all = Array.from({ length: CHUNK_COUNT }, (_, chunk) => chunk);
  if (!before) {
    return all;
  }
  const changed = (col: number, row: number) => {
    const index = hexIndex(col, row);
    return (
      before.terrain[index] !== after.terrain[index] ||
      before.province[index] !== after.province[index]
    );
  };
  return all.filter((chunk) => {
    let found = false;
    forEachHex(chunk, (col, row) => {
      found ||=
        changed(col, row) ||
        // A border may change because of the hex on its other side, in the next chunk.
        DIRECTIONS.some((angle) => {
          const [nextCol, nextRow] = neighbour(col, row, angle);
          return nextRow < MAP_ROWS && changed(nextCol, nextRow);
        });
    });
    return found;
  });
}

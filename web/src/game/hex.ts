// Where hexes are in the world, in pixels at zoom 1. The layout is that of
// server/internal/sim/world: a point at the top, and odd rows half a hex further east.
import { hexIndex, MAP_COLUMNS, MAP_ROWS } from "./worldMap";

export const HEX_WIDTH = 64;
/** From point to point. The slanted sides are as long as the upright ones. */
export const HEX_HEIGHT = (HEX_WIDTH * 2) / Math.sqrt(3);
/** Rows overlap by a quarter of a hex. */
export const ROW_STEP = HEX_HEIGHT * 0.75;

/** The distance after which the world repeats. */
export const WORLD_WIDTH = MAP_COLUMNS * HEX_WIDTH;
/** The part of the world without the jagged northern and southern edges. */
export const WORLD_TOP = HEX_HEIGHT / 4;
export const WORLD_BOTTOM = (MAP_ROWS - 1) * ROW_STEP + HEX_HEIGHT * 0.75;
export const WORLD_HEIGHT = WORLD_BOTTOM - WORLD_TOP;

export interface Point {
  x: number;
  y: number;
}

/** The middle of a hex. In odd rows the last hex reaches half a hex past the seam. */
export function hexCentre(col: number, row: number): Point {
  return {
    x: (col + 0.5 + (row % 2) / 2) * HEX_WIDTH,
    y: HEX_HEIGHT / 2 + row * ROW_STEP,
  };
}

/** A hex by its place in the grid, as the server names it. */
export interface Place {
  readonly column: number;
  readonly row: number;
}

export const placeCentre = ({ column, row }: Place): Point => hexCentre(column, row);

/** How far it is from one x to another, the short way round the world. Negative is west. */
export function shortWay(from: number, to: number): number {
  const east = (((to - from) % WORLD_WIDTH) + WORLD_WIDTH) % WORLD_WIDTH;
  return east > WORLD_WIDTH / 2 ? east - WORLD_WIDTH : east;
}

/** The index of the hex at a place in the world, which may be past the seam but not off the map. */
export function hexIndexAt(x: number, y: number): number {
  const middle = Math.round((y - HEX_HEIGHT / 2) / ROW_STEP);
  let nearest = Number.POSITIVE_INFINITY;
  let result = 0;
  // A hex is the area nearest to its middle, so compare the closest hex of each row around.
  for (let row = Math.max(0, middle - 1); row <= Math.min(MAP_ROWS - 1, middle + 1); row++) {
    const col = Math.floor(x / HEX_WIDTH - (row % 2) / 2);
    const centre = hexCentre(col, row);
    const distance = (centre.x - x) ** 2 + (centre.y - y) ** 2;
    if (distance < nearest) {
      nearest = distance;
      result = hexIndex(col, row);
    }
  }
  return result;
}

/** The directions that visit each pair of neighbours once, as angles from the east. */
export const EAST = 0;
export const SOUTH_EAST = Math.PI / 3;
export const SOUTH_WEST = (2 * Math.PI) / 3;
export const DIRECTIONS = [EAST, SOUTH_EAST, SOUTH_WEST] as const;

/** The column and row of a neighbour. The column may be one off the map; the row must be checked. */
export function neighbour(
  col: number,
  row: number,
  direction: (typeof DIRECTIONS)[number],
): readonly [col: number, row: number] {
  if (direction === EAST) {
    return [col + 1, row];
  }
  return [col + (row % 2) - (direction === SOUTH_WEST ? 1 : 0), row + 1];
}

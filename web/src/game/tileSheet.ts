// Puts the tile images on one canvas, because the graphics card draws a chunk from one texture.
import { HEX_HEIGHT, HEX_WIDTH, hexIndexAt, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "./hex";
import { MAP_COLUMNS, TERRAINS } from "./worldMap";

/** A power of two, or the graphics card cannot make the smaller copies that zooming out needs. */
export const SHEET_SIZE = 1024;
/** Pixels of the sheet per pixel of the world at zoom 1. */
export const SHEET_SCALE = 2;

/** Tiles reach a little over their neighbours, so that no gap shows between them. */
const BLEED = 2;
const TILE_WIDTH = HEX_WIDTH * SHEET_SCALE;
const TILE_HEIGHT = HEX_HEIGHT * SHEET_SCALE;
// The empty space keeps the smaller copies of neighbours apart.
const CELL_WIDTH = 192;
const CELL_HEIGHT = 212;
const PER_ROW = Math.floor(SHEET_SIZE / CELL_WIDTH);

/** The place of the border line, after the terrains. */
export const BORDER_FRAME = TERRAINS.length;
const BORDER_WIDTH = 6;

/** The middle of a cell, by the index of a terrain in TERRAINS or BORDER_FRAME. */
function cellCentre(index: number) {
  return {
    x: ((index % PER_ROW) + 0.5) * CELL_WIDTH,
    y: (Math.floor(index / PER_ROW) + 0.5) * CELL_HEIGHT,
  };
}

/** The part of a cell that is drawn. It is tight, because empty pixels cost as much as others. */
export function sheetFrame(index: number) {
  const { x, y } = cellCentre(index);
  const width = index === BORDER_FRAME ? BORDER_WIDTH + 4 : 2 * Math.ceil(TILE_WIDTH / 2 + BLEED);
  const height = 2 * Math.ceil(TILE_HEIGHT / 2 + 2 * BLEED);
  return { x: x - width / 2, y: y - height / 2, width, height };
}

function hexPath(ctx: CanvasRenderingContext2D, x: number, y: number, bleed: number): void {
  const right = TILE_WIDTH / 2 + bleed;
  const top = TILE_HEIGHT / 2 + (bleed * 2) / Math.sqrt(3);
  ctx.beginPath();
  ctx.moveTo(x, y - top);
  ctx.lineTo(x + right, y - top / 2);
  ctx.lineTo(x + right, y + top / 2);
  ctx.lineTo(x, y + top);
  ctx.lineTo(x - right, y + top / 2);
  ctx.lineTo(x - right, y - top / 2);
  ctx.closePath();
}

/** Draws the sheet and returns the average colour of each terrain. Images are in its order. */
export function drawSheet(
  ctx: CanvasRenderingContext2D,
  images: readonly CanvasImageSource[],
): Colour[] {
  const colours = images.map((image, index) => {
    const { x, y } = cellCentre(index);
    const width = TILE_WIDTH + 2 * BLEED;
    const height = TILE_HEIGHT + 3 * BLEED;
    ctx.save();
    hexPath(ctx, x, y, BLEED);
    ctx.clip();
    ctx.drawImage(image, x - width / 2, y - height / 2, width, height);
    ctx.restore();
    const colour = averageColour(
      ctx.getImageData(x - TILE_WIDTH / 2, y - TILE_HEIGHT / 4, TILE_WIDTH, TILE_HEIGHT / 2).data,
    );
    hexPath(ctx, x, y, 0);
    ctx.strokeStyle = "rgb(0 0 0 / 14%)";
    ctx.lineWidth = 2;
    ctx.stroke();
    return colour;
  });
  const { x, y } = cellCentre(BORDER_FRAME);
  ctx.fillStyle = "#fff";
  // As long as the side of a hex, and a little more to join the next line.
  const length = TILE_HEIGHT / 2 + BORDER_WIDTH / 2;
  ctx.fillRect(x - BORDER_WIDTH / 2, y - length / 2, BORDER_WIDTH, length);
  return colours;
}

export type Colour = readonly [red: number, green: number, blue: number];

/** The average of opaque pixels, given as red, green, blue and alpha. */
export function averageColour(pixels: ArrayLike<number>): Colour {
  const channel = (offset: number) => {
    let sum = 0;
    for (let i = offset; i < pixels.length; i += 4) {
      sum += pixels[i] as number;
    }
    return Math.round((sum * 4) / pixels.length);
  };
  return [channel(0), channel(1), channel(2)];
}

/** The overview is the whole map in one image, about six pixels for each hex. */
export const OVERVIEW_WIDTH = 6 * MAP_COLUMNS;
export const OVERVIEW_HEIGHT = Math.round((OVERVIEW_WIDTH * WORLD_HEIGHT) / WORLD_WIDTH);

/** Returns the index of the hex under each pixel of the overview. It never changes. */
export function overviewHexes(): Uint16Array {
  const hexes = new Uint16Array(OVERVIEW_WIDTH * OVERVIEW_HEIGHT);
  for (let i = 0; i < hexes.length; i++) {
    const x = (i % OVERVIEW_WIDTH) + 0.5;
    const y = Math.floor(i / OVERVIEW_WIDTH) + 0.5;
    hexes[i] = hexIndexAt(
      (x / OVERVIEW_WIDTH) * WORLD_WIDTH,
      WORLD_TOP + (y / OVERVIEW_HEIGHT) * WORLD_HEIGHT,
    );
  }
  return hexes;
}

/** Paints the pixels of the overview, given as red, green, blue and alpha. */
export function paintOverview(
  pixels: Uint8ClampedArray,
  hexes: Uint16Array,
  terrain: Uint8Array,
  colours: readonly Colour[],
): void {
  for (let i = 0; i < hexes.length; i++) {
    const [red, green, blue] = colours[terrain[hexes[i] as number] as number] as Colour;
    pixels[4 * i] = red;
    pixels[4 * i + 1] = green;
    pixels[4 * i + 2] = blue;
    pixels[4 * i + 3] = 255;
  }
}

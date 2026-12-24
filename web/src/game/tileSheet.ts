// Puts the tile images on one canvas, because the graphics card draws a chunk from one texture.
import {
  HEX_HEIGHT,
  HEX_WIDTH,
  hexIndexAt,
  ROW_STEP,
  WORLD_HEIGHT,
  WORLD_TOP,
  WORLD_WIDTH,
} from "./hex";
import { type Look, OVERLAY_ALPHA, OVERLAY_LOOKS } from "./overlayLooks";
import { isFogged, type KnownMap, MAP_COLUMNS, MAP_ROWS, NO_OWNER, TERRAINS } from "./worldMap";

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
/** The place of the fog over a hex, after the border. */
export const FOG_FRAME = BORDER_FRAME + 1;
/** The place of the first look of an overlay, after the fog. The others follow it. */
export const OVERLAY_FRAME = FOG_FRAME + 1;
export const LAST_FRAME = OVERLAY_FRAME + OVERLAY_LOOKS.length - 1;
/** The stripes in the fog. They meet those of the next hex, because a hex is a multiple as wide. */
const STRIPE_STEP = TILE_WIDTH / 4;

/** The middle of a cell, by the index of a terrain in TERRAINS, BORDER_FRAME or FOG_FRAME. */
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
  drawFog(ctx);
  for (const [i, look] of OVERLAY_LOOKS.entries()) {
    drawOverlay(ctx, OVERLAY_FRAME + i, look);
  }
  return colours;
}

/** A hex of an overlay: flat, so that the map shows through it, with the marks of its look. */
function drawOverlay(ctx: CanvasRenderingContext2D, frame: number, { fill, ink, marks }: Look) {
  const { x, y } = cellCentre(frame);
  ctx.save();
  hexPath(ctx, x, y, 0);
  ctx.clip();
  ctx.globalAlpha = OVERLAY_ALPHA;
  ctx.fillStyle = fill;
  ctx.fillRect(x - TILE_WIDTH / 2, y - TILE_HEIGHT / 2, TILE_WIDTH, TILE_HEIGHT);
  ctx.fillStyle = ink;
  ctx.strokeStyle = ink;
  const at = (dx: number, dy: number) => [x + dx * SHEET_SCALE, y + dy * SHEET_SCALE] as const;
  for (const mark of marks) {
    ctx.beginPath();
    if ("radius" in mark) {
      ctx.arc(...at(mark.x, mark.y), mark.radius * SHEET_SCALE, 0, 2 * Math.PI);
      ctx.fill();
    } else {
      ctx.lineWidth = mark.width * SHEET_SCALE;
      ctx.moveTo(...at(...mark.from));
      ctx.lineTo(...at(...mark.to));
      ctx.stroke();
    }
  }
  ctx.restore();
}

/** Fog is dark and striped, so that it can be told from dark terrain without seeing colours. */
function drawFog(ctx: CanvasRenderingContext2D): void {
  const { x, y } = cellCentre(FOG_FRAME);
  ctx.save();
  hexPath(ctx, x, y, 0);
  ctx.clip();
  ctx.fillStyle = "rgb(24 22 34 / 42%)";
  ctx.fillRect(x - TILE_WIDTH / 2, y - TILE_HEIGHT / 2, TILE_WIDTH, TILE_HEIGHT);
  ctx.strokeStyle = "rgb(24 22 34 / 45%)";
  ctx.lineWidth = 7;
  ctx.beginPath();
  // One row up, a stripe is half a hex and one step to the side, where one of that hex goes on.
  const slant = ((TILE_WIDTH / 2 + STRIPE_STEP) / (TILE_HEIGHT * 0.75)) * TILE_HEIGHT;
  for (let at = -4 * TILE_WIDTH; at <= 4 * TILE_WIDTH; at += STRIPE_STEP) {
    ctx.moveTo(x + at - slant / 2, y + TILE_HEIGHT / 2);
    ctx.lineTo(x + at + slant / 2, y - TILE_HEIGHT / 2);
  }
  ctx.stroke();
  ctx.restore();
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

/** The first line of the overview that shows a row of hexes, and the first one after it. */
export function overviewLines(firstRow: number, lastRow: number): [from: number, to: number] {
  const line = (y: number) => ((y - WORLD_TOP) / WORLD_HEIGHT) * OVERVIEW_HEIGHT;
  return [
    Math.max(0, Math.floor(line(firstRow * ROW_STEP))),
    Math.min(OVERVIEW_HEIGHT, Math.ceil(line(lastRow * ROW_STEP + HEX_HEIGHT))),
  ];
}

/** How much of the colour of its owner the land has in the overview. */
const OWNER_SHARE = 0.55;
/** How bright fog is in the overview, between its stripes and on them. */
const FOG_LIGHT = 0.62;
const STRIPE_LIGHT = 0.36;
// In pixels of the overview, wide enough to be seen in the minimap. The width of the
// overview is a multiple of the step, so that the stripes meet at the seam.
const OVERVIEW_STRIPE_STEP = 27;
const OVERVIEW_STRIPE = 11;

/**
 * Paints some lines of the overview, given as red, green, blue and alpha of the whole. The colours
 * are those of the terrains, and of the nations by their number.
 */
export function paintOverview(
  pixels: Uint8ClampedArray,
  hexes: Uint16Array,
  map: KnownMap,
  terrains: readonly Colour[],
  nation: (owner: number) => Colour,
  [from, to]: readonly [from: number, to: number] = [0, OVERVIEW_HEIGHT],
): void {
  // First the colours of the hexes, because each has about 30 pixels. The first and last line may
  // show a hex of the rows around them.
  const plain = new Uint32Array(map.terrain.length);
  const stripes = new Uint32Array(map.terrain.length);
  const width = OVERVIEW_WIDTH;
  const first = Math.max(0, rowOf(hexes[from * width] as number) - 1) * MAP_COLUMNS;
  const last = Math.min(MAP_ROWS, rowOf(hexes[to * width - 1] as number) + 2) * MAP_COLUMNS;
  for (let hex = first; hex < last; hex++) {
    const terrain = terrains[map.terrain[hex] as number] as Colour;
    const owner = map.owner[hex] as number;
    const colour = owner === NO_OWNER ? terrain : mix(terrain, nation(owner), OWNER_SHARE);
    const fogged = isFogged(map, hex);
    plain[hex] = packed(colour, fogged ? FOG_LIGHT : 1);
    stripes[hex] = packed(colour, fogged ? STRIPE_LIGHT : 1);
  }
  const target = new Uint32Array(pixels.buffer, pixels.byteOffset, pixels.length / 4);
  for (let y = from; y < to; y++) {
    for (let x = 0; x < width; x++) {
      const striped = (x + y) % OVERVIEW_STRIPE_STEP < OVERVIEW_STRIPE;
      const at = y * width + x;
      target[at] = (striped ? stripes : plain)[hexes[at] as number] as number;
    }
  }
}

const rowOf = (hex: number) => Math.floor(hex / MAP_COLUMNS);

const mix = (a: Colour, b: Colour, share: number): Colour => {
  const channel = (i: 0 | 1 | 2) => a[i] + (b[i] - a[i]) * share;
  return [channel(0), channel(1), channel(2)];
};

/** An opaque pixel as one number. Every device with a browser stores its lowest byte first. */
function packed([red, green, blue]: Colour, light: number): number {
  const byte = (value: number) => Math.round(value * light);
  return ((255 << 24) | (byte(blue) << 16) | (byte(green) << 8) | byte(red)) >>> 0;
}

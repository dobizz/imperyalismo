import { expect, test, vi } from "vitest";
import {
  averageColour,
  BORDER_FRAME,
  drawSheet,
  OVERVIEW_HEIGHT,
  OVERVIEW_WIDTH,
  overviewHexes,
  paintOverview,
  SHEET_SIZE,
  sheetFrame,
} from "./tileSheet";
import { MAP_COLUMNS, MAP_ROWS, TERRAINS } from "./worldMap";

test("the frames are whole, on the sheet and well apart", () => {
  const frames = Array.from({ length: BORDER_FRAME + 1 }, (_, index) => sheetFrame(index));
  for (const [i, a] of frames.entries()) {
    expect(Object.values(a).every(Number.isInteger)).toBe(true);
    expect(a.x).toBeGreaterThanOrEqual(0);
    expect(a.x + a.width).toBeLessThanOrEqual(SHEET_SIZE);
    expect(a.y + a.height).toBeLessThanOrEqual(SHEET_SIZE);
    for (const b of frames.slice(i + 1)) {
      const gapX = Math.max(a.x, b.x) - Math.min(a.x + a.width, b.x + b.width);
      const gapY = Math.max(a.y, b.y) - Math.min(a.y + a.height, b.y + b.height);
      expect(Math.max(gapX, gapY)).toBeGreaterThanOrEqual(32);
    }
  }
});

test("averages red, green and blue", () => {
  expect(averageColour([0, 10, 20, 255, 100, 30, 21, 255])).toEqual([50, 20, 21]);
});

test("draws each image cut to a hex, and returns its colour", () => {
  const ctx = {
    ...Object.fromEntries(
      ["save", "restore", "beginPath", "moveTo", "lineTo", "closePath", "stroke"].map((name) => [
        name,
        vi.fn(),
      ]),
    ),
    clip: vi.fn(),
    drawImage: vi.fn(),
    fillRect: vi.fn(),
    getImageData: vi.fn(() => ({ data: [1, 2, 3, 255] })),
  };
  const images = TERRAINS.map(() => document.createElement("img"));
  const colours = drawSheet(ctx as unknown as CanvasRenderingContext2D, images);
  expect(colours).toEqual(TERRAINS.map(() => [1, 2, 3]));
  expect(ctx.drawImage.mock.calls.map(([image]) => image)).toEqual(images);
  expect(ctx.clip).toHaveBeenCalledTimes(images.length);
  expect(ctx.fillRect).toHaveBeenCalledOnce();
});

test("the overview shows each hex in its colour", () => {
  const hexes = overviewHexes();
  expect(new Set(hexes).size).toBe(MAP_COLUMNS * MAP_ROWS);
  // The last hex of the second row reaches over the seam.
  expect(hexes[8 * OVERVIEW_WIDTH]).toBe(2 * MAP_COLUMNS - 1);

  const pixels = new Uint8ClampedArray(4 * OVERVIEW_WIDTH * OVERVIEW_HEIGHT);
  const terrain = new Uint8Array(MAP_COLUMNS * MAP_ROWS);
  terrain[hexes.at(-1) as number] = 1;
  paintOverview(pixels, hexes, terrain, [
    [1, 2, 3],
    [4, 5, 6],
  ]);
  expect([...pixels.slice(0, 4)]).toEqual([1, 2, 3, 255]);
  expect([...pixels.slice(-4)]).toEqual([4, 5, 6, 255]);
});

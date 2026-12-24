import { expect, test, vi } from "vitest";
import { OVERLAY_LOOKS } from "./overlayLooks";
import { plainMap } from "./testMap";
import {
  averageColour,
  type Colour,
  drawSheet,
  LAST_FRAME,
  OVERVIEW_HEIGHT,
  OVERVIEW_WIDTH,
  overviewHexes,
  overviewLines,
  paintOverview,
  SHEET_SIZE,
  sheetFrame,
} from "./tileSheet";
import { MAP_COLUMNS, MAP_ROWS, TERRAINS } from "./worldMap";

test("the frames are whole, on the sheet and well apart", () => {
  const frames = Array.from({ length: LAST_FRAME + 1 }, (_, index) => sheetFrame(index));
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
      [
        "save",
        "restore",
        "beginPath",
        "moveTo",
        "lineTo",
        "closePath",
        "stroke",
        "arc",
        "fill",
      ].map((name) => [name, vi.fn()]),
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
  // The fog and the looks of overlays are cut to a hex too, and the border is a rectangle.
  expect(ctx.clip).toHaveBeenCalledTimes(images.length + 1 + OVERLAY_LOOKS.length);
  expect(ctx.fillRect).toHaveBeenCalledTimes(2 + OVERLAY_LOOKS.length);
});

test("the overview shows each hex in its colour", () => {
  const hexes = overviewHexes();
  expect(new Set(hexes).size).toBe(MAP_COLUMNS * MAP_ROWS);
  // The last hex of the second row reaches over the seam.
  expect(hexes[8 * OVERVIEW_WIDTH]).toBe(2 * MAP_COLUMNS - 1);

  const pixels = new Uint8ClampedArray(4 * OVERVIEW_WIDTH * OVERVIEW_HEIGHT);
  const map = plainMap("unknown");
  map.terrain[hexes.at(-1) as number] = 1;
  map.visible[hexes.at(-1) as number] = 1;
  const colours: Colour[] = [
    [1, 2, 3],
    [4, 5, 6],
  ];
  paintOverview(pixels, hexes, map, colours, () => [0, 0, 0]);
  expect([...pixels.slice(0, 4)]).toEqual([1, 2, 3, 255]);
  expect([...pixels.slice(-4)]).toEqual([4, 5, 6, 255]);
});

test("the overview shows owners, and fog as dark stripes, in the lines that it is asked for", () => {
  const hexes = overviewHexes();
  const pixels = new Uint8ClampedArray(4 * OVERVIEW_WIDTH * OVERVIEW_HEIGHT);
  const map = plainMap("unknown");
  map.terrain.fill(1);
  map.owner.fill(3, 0, MAP_COLUMNS);
  map.visible.fill(1, 0, MAP_COLUMNS);
  const nation = vi.fn((): Colour => [0, 200, 0]);
  const lines = overviewLines(0, 1);
  paintOverview(pixels, hexes, map, [[], [100, 100, 100]] as unknown as Colour[], nation, lines);
  expect(nation).toHaveBeenLastCalledWith(3);
  expect([...pixels.slice(0, 3)]).toEqual([45, 155, 45]);
  const line = (lines[1] - 1) * OVERVIEW_WIDTH;
  const reds = new Set(
    Array.from({ length: OVERVIEW_WIDTH }, (_, x) => pixels[4 * (line + x)] as number),
  );
  expect([...reds].sort()).toEqual([36, 62]);
  expect(pixels[4 * lines[1] * OVERVIEW_WIDTH + 3]).toBe(0);
});

test("the lines of the overview hold all of their rows", () => {
  const hexes = overviewHexes();
  const rows = (line: number) =>
    Array.from({ length: OVERVIEW_WIDTH }, (_, x) =>
      Math.floor((hexes[line * OVERVIEW_WIDTH + x] as number) / MAP_COLUMNS),
    );
  const [from, to] = overviewLines(40, 41);
  expect(Math.max(...rows(from - 1))).toBeLessThan(40);
  expect(Math.min(...rows(to))).toBeGreaterThan(41);
  expect(overviewLines(0, MAP_ROWS - 1)).toEqual([0, OVERVIEW_HEIGHT]);
});

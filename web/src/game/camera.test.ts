import { describe, expect, test } from "vitest";
import {
  centreOn,
  isVisible,
  limitView,
  MAX_ZOOM,
  minZoom,
  panBy,
  seamCopy,
  type View,
  visibleAreas,
  wheelFactor,
  wrap,
  zoomAt,
} from "./camera";
import { HEX_WIDTH, WORLD_BOTTOM, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "./hex";

const screen = { width: 1000, height: 500 };
const middle: View = { x: WORLD_WIDTH / 2, y: WORLD_HEIGHT / 2, zoom: 1 };

/** The place in the world under a point of the screen. */
const under = (view: View, x: number, y: number) => ({
  x: wrap(view.x + (x - screen.width / 2) / view.zoom),
  y: view.y + (y - screen.height / 2) / view.zoom,
});

describe("limits", () => {
  test("the camera wraps east to west", () => {
    expect(limitView({ ...middle, x: -10 }, screen).x).toBe(WORLD_WIDTH - 10);
    expect(limitView({ ...middle, x: WORLD_WIDTH + 10 }, screen).x).toBe(10);
  });

  test("the camera stops at the northern and southern edges", () => {
    const north = limitView({ ...middle, y: -9999 }, screen);
    const south = limitView({ ...middle, y: 99_999 }, screen);
    expect(under(north, 0, 0).y).toBeCloseTo(WORLD_TOP);
    expect(under(south, 0, screen.height).y).toBeCloseTo(WORLD_BOTTOM);
  });

  test.each([
    ["wide", { width: 3000, height: 300 }],
    ["tall", { width: 300, height: 900 }],
    ["enormous", { width: 60_000, height: 9000 }],
  ])("a %s screen never shows a place twice or beyond the edges", (_, size) => {
    const { zoom } = limitView({ ...middle, zoom: 0 }, size);
    expect(zoom).toBe(minZoom(size));
    expect(size.width / zoom).toBeLessThanOrEqual(WORLD_WIDTH - HEX_WIDTH + 0.001);
    expect(size.height / zoom).toBeLessThanOrEqual(WORLD_HEIGHT + 0.001);
  });

  test("zooming in stops at the size of the tile images", () => {
    expect(limitView({ ...middle, zoom: 99 }, screen).zoom).toBe(MAX_ZOOM);
  });
});

test("panning moves by screen pixels at every zoom", () => {
  const view = panBy({ ...middle, zoom: 0.5 }, 10, -20, screen);
  expect(view).toEqual({ x: middle.x + 20, y: middle.y - 40, zoom: 0.5 });
});

describe("zooming", () => {
  test.each([0.5, 1.7])("by %f keeps the place under the pointer", (factor) => {
    const pointer = { x: 900, y: 100 };
    const view = zoomAt(middle, factor, pointer, screen);
    expect(view.zoom).toBeCloseTo(factor);
    const before = under(middle, pointer.x, pointer.y);
    const after = under(view, pointer.x, pointer.y);
    expect(after.x).toBeCloseTo(before.x);
    expect(after.y).toBeCloseTo(before.y);
  });

  test("at a limit does not move the camera", () => {
    const view = { ...middle, zoom: MAX_ZOOM };
    expect(zoomAt(view, 2, { x: 0, y: 0 }, screen)).toEqual(view);
  });

  test("the wheel zooms in when turned up, and back by the same turn", () => {
    expect(wheelFactor(-100)).toBeGreaterThan(1);
    expect(wheelFactor(-100) * wheelFactor(100)).toBeCloseTo(1);
    expect(wheelFactor(1e9)).toBe(wheelFactor(300));
  });
});

test("the world is drawn twice only near the seam", () => {
  expect(seamCopy(middle, screen)).toBe(0);
  expect(seamCopy({ ...middle, x: 100 }, screen)).toBe(WORLD_WIDTH);
  expect(seamCopy({ ...middle, x: WORLD_WIDTH - 100 }, screen)).toBe(-WORLD_WIDTH);
  // The last hexes of odd rows reach over the seam.
  expect(seamCopy({ ...middle, x: screen.width / 2 + HEX_WIDTH / 2 }, screen)).toBe(WORLD_WIDTH);
});

test("sees boxes on the screen, also across the seam", () => {
  const box = (left: number, top: number) => ({ left, top, width: 10, height: 10 });
  expect(isVisible(box(middle.x, middle.y), middle, screen)).toBe(true);
  expect(isVisible(box(middle.x + 501, middle.y), middle, screen)).toBe(false);
  expect(isVisible(box(middle.x - 511, middle.y), middle, screen)).toBe(false);
  expect(isVisible(box(middle.x, middle.y + 251), middle, screen)).toBe(false);
  expect(isVisible(box(middle.x, middle.y - 261), middle, screen)).toBe(false);
  const west = { ...middle, x: 100 };
  const east = { ...middle, x: WORLD_WIDTH - 100 };
  expect(isVisible(box(WORLD_WIDTH - 50, middle.y), west, screen)).toBe(true);
  expect(isVisible(box(50, middle.y), east, screen)).toBe(true);
});

describe("the minimap", () => {
  test("shows one area, or two across the seam", () => {
    const [area, ...none] = visibleAreas(middle, screen);
    expect(none).toEqual([]);
    expect(area?.left).toBeCloseTo(0.5 - 500 / WORLD_WIDTH);
    expect(area?.width).toBeCloseTo(1000 / WORLD_WIDTH);
    expect(area?.height).toBeCloseTo(500 / WORLD_HEIGHT);

    const areas = visibleAreas({ ...middle, x: 0 }, screen);
    expect(areas).toHaveLength(2);
    expect(areas[0]?.left).toBeCloseTo(1 - 500 / WORLD_WIDTH);
    expect(areas[1]?.left).toBe(0);
    expect((areas[0]?.width ?? 0) + (areas[1]?.width ?? 0)).toBeCloseTo(1000 / WORLD_WIDTH);
  });

  test("moves the camera to a place, within the limits", () => {
    const view = centreOn(middle, { x: 0.25, y: 0.5 }, screen);
    expect(view.x).toBe(WORLD_WIDTH / 4);
    expect(view.y).toBeCloseTo(WORLD_TOP + WORLD_HEIGHT / 2);
    expect(centreOn(middle, { x: 0.5, y: 0 }, screen).y).toBe(WORLD_TOP + 250);
  });
});

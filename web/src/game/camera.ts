// The camera as plain numbers. Every function returns a view within the limits.
import { HEX_WIDTH, type Point, WORLD_BOTTOM, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "./hex";

/** What the camera looks at: the middle of the screen in the world, with x inside the world. */
export interface View extends Point {
  zoom: number;
}

export interface Size {
  width: number;
  height: number;
}

/** A rectangle in the world, or in fractions of the map. */
export interface Box {
  left: number;
  top: number;
  width: number;
  height: number;
}

/** A hex is then 128 pixels wide, the size of a tile image. */
export const MAX_ZOOM = 2;

/** The smallest zoom at which the screen shows nothing twice and nothing beyond the poles. */
export function minZoom(screen: Size): number {
  // One hex less than the world, so that one copy on one side is always enough. See seamCopy.
  return Math.max(screen.height / WORLD_HEIGHT, screen.width / (WORLD_WIDTH - HEX_WIDTH));
}

const clamp = (value: number, low: number, high: number) => Math.min(high, Math.max(low, value));

export const wrap = (x: number) => ((x % WORLD_WIDTH) + WORLD_WIDTH) % WORLD_WIDTH;

export function limitView(view: View, screen: Size): View {
  const lowest = minZoom(screen);
  const zoom = clamp(view.zoom, lowest, Math.max(lowest, MAX_ZOOM));
  const half = screen.height / 2 / zoom;
  return { x: wrap(view.x), y: clamp(view.y, WORLD_TOP + half, WORLD_BOTTOM - half), zoom };
}

/** Moves the camera by a distance on the screen. */
export function panBy(view: View, dx: number, dy: number, screen: Size): View {
  return limitView({ ...view, x: view.x + dx / view.zoom, y: view.y + dy / view.zoom }, screen);
}

/** Zooms so that the place under the pointer stays there, as far as the limits allow. */
export function zoomAt(view: View, factor: number, pointer: Point, screen: Size): View {
  const { zoom } = limitView({ ...view, zoom: view.zoom * factor }, screen);
  const moved = 1 / view.zoom - 1 / zoom;
  return limitView(
    {
      x: view.x + (pointer.x - screen.width / 2) * moved,
      y: view.y + (pointer.y - screen.height / 2) * moved,
      zoom,
    },
    screen,
  );
}

/** How much a turn of the mouse wheel changes the zoom. One notch is about 100. */
export function wheelFactor(deltaY: number): number {
  return Math.exp(-clamp(deltaY, -300, 300) * 0.0015);
}

/**
 * How far to move the camera to see the far side of the seam, or 0 if the screen does not reach it.
 * Near the seam the world is drawn twice: once from the view and once from there.
 */
export function seamCopy(view: View, screen: Size): number {
  const half = screen.width / 2 / view.zoom;
  // The last hex of odd rows reaches half a hex over the seam, and tiles overlap a little.
  if (view.x - half < HEX_WIDTH * 0.6) {
    return WORLD_WIDTH;
  }
  return view.x + half > WORLD_WIDTH ? -WORLD_WIDTH : 0;
}

/** Whether a box in the world is on the screen, on either side of the seam. */
export function isVisible(box: Box, view: View, screen: Size): boolean {
  const halfWidth = screen.width / 2 / view.zoom;
  const halfHeight = screen.height / 2 / view.zoom;
  if (box.top > view.y + halfHeight || box.top + box.height < view.y - halfHeight) {
    return false;
  }
  const copy = seamCopy(view, screen);
  return [view.x, view.x + copy].some(
    (x) => box.left <= x + halfWidth && box.left + box.width >= x - halfWidth,
  );
}

/** The parts of the map on the screen: two when it reaches over the seam. */
export function visibleAreas(view: View, screen: Size): Box[] {
  const width = screen.width / view.zoom / WORLD_WIDTH;
  const height = screen.height / view.zoom / WORLD_HEIGHT;
  const top = (view.y - WORLD_TOP) / WORLD_HEIGHT - height / 2;
  const left = wrap(view.x - screen.width / 2 / view.zoom) / WORLD_WIDTH;
  if (left + width <= 1) {
    return [{ left, top, width, height }];
  }
  return [
    { left, top, width: 1 - left, height },
    { left: 0, top, width: left + width - 1, height },
  ];
}

/** Moves the camera to a place given in fractions of the map. */
export function centreOn(view: View, place: Point, screen: Size): View {
  return limitView(
    { x: place.x * WORLD_WIDTH, y: WORLD_TOP + place.y * WORLD_HEIGHT, zoom: view.zoom },
    screen,
  );
}

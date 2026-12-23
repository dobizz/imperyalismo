// What the player's orders look like on the map: rings around selected units, their ways and the box
// that selects them.
import type { GameObjects, Scene } from "phaser";
import type { GameEvents } from "./bridge";
import { type Box, wrap } from "./camera";
import { hexCentre, type Point, shortWay, WORLD_WIDTH } from "./hex";
import { MAP_COLUMNS } from "./worldMap";

const RING = 0xffe27a;
const PREVIEW = 0xffffff;
const ROUTE = 0xffe27a;

export class OrderLayer {
  readonly #graphics: GameObjects.Graphics;
  #ways: GameEvents["ways"] = { preview: [], routes: [] };
  #box: Box | undefined;
  #empty = true;

  constructor(scene: Scene, depth: number) {
    this.#graphics = scene.add.graphics().setDepth(depth);
  }

  showWays(ways: GameEvents["ways"]): void {
    this.#ways = ways;
  }

  /** The box in the world, from where the drag began to where it is, or nothing. */
  showBox(box: Box | undefined): void {
    this.#box = box;
  }

  /** Draws everything anew, as the marks may move. Lines have the same width at every zoom. */
  draw(marks: readonly (Point & { size: number })[], zoom: number): void {
    const { preview, routes } = this.#ways;
    const box = this.#box;
    const empty = !box && marks.length + preview.length + routes.length === 0;
    if (empty && this.#empty) {
      return;
    }
    this.#empty = empty;
    const graphics = this.#graphics.clear();
    this.#lines(routes, ROUTE, 2 / zoom);
    this.#lines(preview, PREVIEW, 3 / zoom);
    graphics.lineStyle(2 / zoom, RING, 1);
    for (const { x, y, size } of marks) {
      graphics.strokeCircle(wrap(x), y, size / 2 + 2 / zoom);
    }
    if (box) {
      graphics.lineStyle(1.5 / zoom, PREVIEW, 1);
      for (const left of copies(box.left, box.left + box.width)) {
        graphics.strokeRect(box.left + left, box.top, box.width, box.height);
      }
    }
  }

  /** Draws ways, with a dot where each ends. */
  #lines(ways: readonly (readonly number[])[], colour: number, width: number): void {
    const graphics = this.#graphics;
    graphics.lineStyle(width, colour, 0.9).fillStyle(colour, 0.9);
    for (const way of ways) {
      const points: Point[] = [];
      for (const hex of way) {
        const centre = hexCentre(hex % MAP_COLUMNS, Math.floor(hex / MAP_COLUMNS));
        const last = points.at(-1);
        points.push(last ? { x: last.x + shortWay(last.x, centre.x), y: centre.y } : centre);
      }
      const end = points.at(-1);
      if (!end) {
        continue;
      }
      const xs = points.map(({ x }) => x);
      for (const shift of copies(Math.min(...xs), Math.max(...xs))) {
        graphics.beginPath();
        for (const [i, { x, y }] of points.entries()) {
          if (i === 0) {
            graphics.moveTo(x + shift, y);
          } else {
            graphics.lineTo(x + shift, y);
          }
        }
        graphics.strokePath();
        graphics.fillCircle(end.x + shift, end.y, 2 * width);
      }
    }
  }
}

/** How far to move something to draw it on both sides of the seam that it reaches over. */
function copies(left: number, right: number): number[] {
  return [0, ...(left < 0 ? [WORLD_WIDTH] : []), ...(right > WORLD_WIDTH ? [-WORLD_WIDTH] : [])];
}

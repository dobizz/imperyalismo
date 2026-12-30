// Shows the sieges and occupations at their towns: a ring that fills as a siege goes on, and how long it
// takes yet. Both keep their size on the screen.
import type { GameObjects, Scene } from "phaser";

import type { SiegeMark } from "./bridge";
import { HEX_WIDTH, hexCentre, WORLD_WIDTH } from "./hex";
import { textScale } from "./textScale";
import { MAP_COLUMNS } from "./worldMap";

/** Around the town, and never smaller than this on the screen. */
const RADIUS = 0.42 * HEX_WIDTH;
const LEAST_RADIUS = 11;
const TRACK = 0x1c1b22;
/** What the player's nation does, and what is done to it. The text says which, and the rings differ in width too. */
const OWN = 0xffe27a;
const THREAT = 0xff5a4a;
/** A ring starts at the top. */
const TOP = -Math.PI / 2;

export class SiegeLayer {
  readonly #scene: Scene;
  readonly #depth: number;
  readonly #graphics: GameObjects.Graphics;
  readonly #texts: GameObjects.Text[] = [];
  #marks: readonly SiegeMark[] = [];
  #drawnFor = 0;

  constructor(scene: Scene, depth: number) {
    this.#scene = scene;
    this.#depth = depth;
    this.#graphics = scene.add.graphics().setDepth(depth);
  }

  show(marks: readonly SiegeMark[]): void {
    this.#marks = marks;
    this.#drawnFor = 0;
  }

  /** Draws them again if they or the zoom have changed. */
  draw(zoom: number): void {
    if (this.#drawnFor === zoom) {
      return;
    }
    this.#drawnFor = zoom;
    const graphics = this.#graphics.clear();
    for (const text of this.#texts.slice(this.#marks.length)) {
      text.setVisible(false);
    }
    const radius = Math.max(RADIUS, LEAST_RADIUS / zoom);
    for (const [i, { hex, done, own, text }] of this.#marks.entries()) {
      const { x, y } = hexCentre(hex % MAP_COLUMNS, Math.floor(hex / MAP_COLUMNS));
      const colour = own ? OWN : THREAT;
      const width = (own ? 4 : 6) / zoom;
      graphics.lineStyle(width + 3 / zoom, TRACK, 0.8).strokeCircle(x, y, radius);
      if (done === undefined) {
        // Nothing fills up here, so the ring is whole.
        graphics.lineStyle(width, colour, 1).strokeCircle(x, y, radius);
      } else if (done > 0) {
        graphics.lineStyle(width, colour, 1).beginPath();
        graphics.arc(x, y, radius, TOP, TOP + 2 * Math.PI * done).strokePath();
      }
      this.#text(i)
        .setText(text)
        .setPosition(x % WORLD_WIDTH, y - radius - 4 / zoom)
        .setScale(1 / zoom)
        .setVisible(true);
    }
  }

  #text(i: number): GameObjects.Text {
    this.#texts[i] ??= this.#scene.add
      .text(0, 0, "", {
        fontFamily: "system-ui, sans-serif",
        fontSize: 14 * textScale(),
        color: "#ffffff",
        backgroundColor: "#1c1b22",
        padding: { x: 4, y: 2 },
      })
      .setOrigin(0.5, 1)
      .setDepth(this.#depth);
    return this.#texts[i];
  }
}

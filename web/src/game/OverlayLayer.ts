// Colours some hexes on request. It is drawn like the tiles, so it is built only when it changes, costs the
// same at every zoom, and the seam camera shows its copies.
import type { GameObjects, Scene } from "phaser";
import { hexCentre } from "./hex";
import type { OverlayArea } from "./overlayLooks";
import { OVERLAY_FRAME, SHEET_SCALE } from "./tileSheet";
import { MAP_COLUMNS } from "./worldMap";

export class OverlayLayer {
  readonly #scene: Scene;
  readonly #texture: string;
  readonly #depth: number;
  /** Made when it is first needed, which in most matches is never. */
  #layer: GameObjects.SpriteGPULayer | undefined;

  constructor(scene: Scene, texture: string, depth: number) {
    this.#scene = scene;
    this.#texture = texture;
    this.#depth = depth;
  }

  show(areas: readonly OverlayArea[]): void {
    const count = areas.reduce((sum, { hexes }) => sum + hexes.length, 0);
    if (!this.#layer && count === 0) {
      return;
    }
    this.#layer ??= this.#scene.add.spriteGPULayer(this.#texture, 1).setDepth(this.#depth);
    this.#layer.setVisible(count > 0);
    this.#layer.resize(count, true);
    const scale = 1 / SHEET_SCALE;
    for (const { look, hexes } of areas) {
      for (const hex of hexes) {
        const { x, y } = hexCentre(hex % MAP_COLUMNS, Math.floor(hex / MAP_COLUMNS));
        this.#layer.addMember({
          ...{ x, y, scaleX: scale, scaleY: scale },
          frame: OVERLAY_FRAME + look,
        });
      }
    }
  }
}

// Puts the marks of a fight on one canvas, because the graphics card draws them all from one texture.
import type { AssetName } from "./assets";
import type { EffectKind } from "./effects";

const CELL = 128;
/** Powers of two, for the smaller copies that zooming out needs. */
export const EFFECT_SHEET = { width: 4 * CELL, height: CELL };
/** Pixels of the sheet for a mark of size 1. */
export const EFFECT_PIXELS = CELL;

export const effectName = (kind: EffectKind) => `effect.${kind}` as const satisfies AssetName;

export const effectFrame = (frame: number) => ({
  x: frame * CELL,
  y: 0,
  width: CELL,
  height: CELL,
});

/** Draws the sheet from the images of the marks, in the order of their frames. */
export function drawEffectSheet(
  ctx: CanvasRenderingContext2D,
  images: readonly CanvasImageSource[],
): void {
  for (const [frame, image] of images.entries()) {
    const { x, y, width, height } = effectFrame(frame);
    ctx.drawImage(image, x, y, width, height);
  }
}

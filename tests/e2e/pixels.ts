import { readFileSync } from "node:fs";
import type { Page } from "@playwright/test";
import { TERRAINS } from "../../web/src/game/worldMap";

const assets = new URL("../../web/public/assets/", import.meta.url);
/** The public geography. */
export const world: { terrain: string[] } = JSON.parse(
  readFileSync(new URL("map/world.json", assets), "utf8"),
);

/** The flat colour of each terrain, from its tile. */
export const colours = TERRAINS.map((terrain) => {
  const tile = readFileSync(new URL(`tiles/${terrain}.svg`, assets), "utf8");
  const [, hex = ""] = /<rect [^>]*fill="#(\w{6})"/.exec(tile) ?? [];
  return [0, 2, 4].map((at) => Number.parseInt(hex.slice(at, at + 2), 16));
});

/** Reads the colours at some points of a real screenshot. */
export async function readColours(
  page: Page,
  points: { x: number; y: number }[],
): Promise<number[][]> {
  const png = (await page.screenshot()).toString("base64");
  return page.evaluate(
    async ({ png, points }) => {
      const blob = await (await fetch(`data:image/png;base64,${png}`)).blob();
      const image = await createImageBitmap(blob);
      // Not in the page, so it does not count as a second canvas of the game.
      const context = new OffscreenCanvas(image.width, image.height).getContext("2d");
      context?.drawImage(image, 0, 0);
      // All at once: reading single pixels takes seconds.
      const data = context?.getImageData(0, 0, image.width, image.height).data;
      return points.map(({ x, y }) => {
        const at = 4 * (Math.floor(y) * image.width + Math.floor(x));
        return [...(data?.slice(at, at + 3) ?? [])];
      });
    },
    { png, points },
  );
}

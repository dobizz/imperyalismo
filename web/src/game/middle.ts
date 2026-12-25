import type { Box } from "./camera";
import { hexIndexAt, WORLD_HEIGHT, WORLD_TOP, WORLD_WIDTH } from "./hex";

/** The hex in the middle of the screen, from the parts of the map that are on it. */
export function middleHex(areas: readonly Box[]): number | undefined {
  const [first] = areas;
  if (!first) {
    return undefined;
  }
  // Over the seam there are two parts, and the first is the western one.
  const width = areas.reduce((sum, area) => sum + area.width, 0);
  const x = (first.left + width / 2) % 1;
  const y = first.top + first.height / 2;
  return hexIndexAt(x * WORLD_WIDTH, WORLD_TOP + y * WORLD_HEIGHT);
}

import type { HexRow } from "../../net/view";

export interface ForeignProvince {
  readonly province: string;
  /** Who owned it when it was last seen. */
  readonly owner: string;
}

/**
 * The provinces of other nations that the player knows of. The owner is that of the hex that was seen
 * last, as the server takes it. The server still decides what can be aimed at.
 */
export function foreignProvinces(
  hexes: readonly HexRow[],
  own: string | undefined,
): ForeignProvince[] {
  const seen = new Map<string, { at: number; owner: string }>();
  for (const row of hexes) {
    for (const hex of row) {
      if (!hex?.province) {
        continue;
      }
      const at = hex.visible ? Number.POSITIVE_INFINITY : hex.lastSeenTick;
      const before = seen.get(hex.province);
      if (!before || at > before.at) {
        seen.set(hex.province, { at, owner: hex.owner });
      }
    }
  }
  return [...seen]
    .filter(([, { owner }]) => owner !== "" && owner !== own)
    .map(([province, { owner }]) => ({ province, owner }));
}

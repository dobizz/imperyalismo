/** The overlay of the map that shows where supply reaches. The server says where that is. */
import type { OverlayArea } from "../../game/overlayLooks";
import { MAP_COLUMNS, TERRAINS } from "../../game/worldMap";
import type { View } from "../../net/view";
import type { MapOverlay } from "../match/useMapOverlay";

/** How the overlay draws what the supply of land units and that of ships reaches. */
export const LAND_LOOK = 0;
export const SEA_LOOK = 3;

const COAST = TERRAINS.indexOf("coast");

/** The hexes of stretches: pairs of how many come after the last one, and how many are in this one. */
export function hexesOf(stretches: readonly number[]): number[] {
  const hexes: number[] = [];
  let at = 0;
  for (let i = 0; i + 1 < stretches.length; i += 2) {
    at += stretches[i] as number;
    for (const end = at + (stretches[i + 1] as number); at < end; at++) {
      hexes.push(at);
    }
  }
  return hexes;
}

/** Only hexes that the player has explored are coloured. */
function supplyAreas(view: View | null): OverlayArea[] {
  if (!view?.supplyReach) {
    return [];
  }
  const { land, sea } = view.supplyReach;
  const known = (hexes: number[], water: boolean) =>
    hexes.filter((index) => {
      const hex = view.hexes[Math.floor(index / MAP_COLUMNS)]?.[index % MAP_COLUMNS];
      return hex !== undefined && hex.terrain >= COAST === water;
    });
  return [
    { look: LAND_LOOK, hexes: known(hexesOf(land), false) },
    { look: SEA_LOOK, hexes: known(hexesOf(sea), true) },
  ];
}

export const SUPPLY_OVERLAY: MapOverlay = {
  parts: (view) => [view?.hexes, view?.supplyReach],
  areas: supplyAreas,
};

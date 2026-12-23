import type { View } from "../net/view";
import { placeCentre, shortWay } from "./hex";
import { type KnownMap, MAP_COLUMNS } from "./worldMap";

export const placeOf = (index: number) => ({
  column: index % MAP_COLUMNS,
  row: Math.floor(index / MAP_COLUMNS),
});

/**
 * Where the player's towns are: the one that is nearest to all others, or else a unit. The map starts
 * there. The browser tests use this to know where things are on the screen.
 */
export function homeOf(view: View): KnownMap["home"] {
  const own = [...view.towns]
    .map(placeOf)
    .filter(({ column, row }) => view.hexes[row]?.[column]?.owner === view.nation);
  if (own.length === 0) {
    own.push(...[...view.units.values()].filter(({ owner }) => owner === view.nation).slice(0, 1));
  }
  let best: KnownMap["home"];
  let least = Number.POSITIVE_INFINITY;
  for (const place of own) {
    const here = placeCentre(place);
    let sum = 0;
    for (const other of own) {
      const there = placeCentre(other);
      sum += Math.hypot(shortWay(here.x, there.x), there.y - here.y);
    }
    if (sum < least) {
      least = sum;
      best = { col: place.column, row: place.row };
    }
  }
  return best;
}

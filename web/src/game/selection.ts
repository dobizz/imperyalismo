/** Which units the player has selected and what follows from it for display. All of it is pure. */
import type { View } from "../net/view";
import { findPath } from "./path";
import { hexIndex, MAP_COLUMNS } from "./worldMap";

/** What the client needs to show a way, from the catalogue. */
export interface Movement {
  readonly landCosts: readonly number[];
  readonly seaCosts: readonly number[];
  /** The keys of the units that move on water. */
  readonly ships: ReadonlySet<string>;
  /** The most units that one order may name. */
  readonly unitsPerOrder: number;
  /** The most waypoints of a patrol. */
  readonly waypointsPerOrder: number;
}

/** Ways are worked out for units on this many hexes at most, because each takes a while. */
export const MOST_PREVIEWS = 12;

/** Returns those of the units that are in view and the player's own. The same set if that is all. */
export function prune(ids: ReadonlySet<bigint>, view: View): ReadonlySet<bigint> {
  const own = [...ids].filter((id) => view.units.get(id)?.owner === view.nation);
  return own.length === ids.size ? ids : new Set(own);
}

/** Returns the new selection after some units were picked, added to the old one or in its place. */
export function choose(
  old: ReadonlySet<bigint>,
  ids: readonly bigint[],
  add: boolean,
): ReadonlySet<bigint> {
  return new Set(add ? [...old, ...ids] : ids);
}

/** Splits a list into parts that are not longer than one order takes. */
export function parts<T>(list: readonly T[], size: number): T[][] {
  const result: T[][] = [];
  for (let start = 0; start < list.length; start += size) {
    result.push(list.slice(start, start + size));
  }
  return result;
}

/** The routes that the server reports for the units, each once, from the hex of the unit. */
export function routesOf(view: View, ids: ReadonlySet<bigint>): number[][] {
  const routes = new Map<string, number[]>();
  for (const id of ids) {
    const unit = view.units.get(id);
    if (unit?.route) {
      const route = [hexIndex(unit.column, unit.row), ...unit.route];
      routes.set(route.join(), route);
    }
  }
  return [...routes.values()];
}

/**
 * The ways that the units would take to a hex, as far as the player knows the map. Units that stand
 * together and move alike share one. `blocked` says that none of them would have a way.
 */
export function previewWays(
  view: View,
  ids: ReadonlySet<bigint>,
  target: number,
  { landCosts, seaCosts, ships }: Movement,
): { ways: number[][]; blocked: boolean } {
  const terrainAt = (index: number) =>
    view.hexes[Math.floor(index / MAP_COLUMNS)]?.[index % MAP_COLUMNS]?.terrain ?? 0;
  const starts = new Map<string, { from: number; costs: readonly number[] }>();
  for (const id of ids) {
    const unit = view.units.get(id);
    if (unit && starts.size < MOST_PREVIEWS) {
      const sea = ships.has(unit.type);
      const from = hexIndex(unit.column, unit.row);
      starts.set(`${from} ${sea}`, { from, costs: sea ? seaCosts : landCosts });
    }
  }
  const ways = [...starts.values()].flatMap(({ from, costs }) => {
    const way = findPath(from, target, terrainAt, costs);
    return way ? [way] : [];
  });
  return { ways, blocked: starts.size > 0 && ways.length === 0 };
}

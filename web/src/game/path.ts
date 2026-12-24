/**
 * The cheapest way between two hexes, only to show it before an order. The server plans the way that a
 * unit takes, see server/internal/sim/world/path.go. This is the same search with the same tie breaks,
 * so both agree where the player and the server know the same. pathCases.json checks that they do.
 *
 * Hexes are indexes: row times the width of the map, plus column.
 */
import { MAP_COLUMNS, MAP_ROWS } from "./worldMap";

/** What it costs to enter a hex, by the number of its terrain. 0 is unexplored. A cost of 0 bars it. */
export type Costs = readonly number[];

/** Returns the number of the terrain of a hex, or 0 if the player does not know it. */
export type TerrainAt = (index: number) => number;

/** East, north-east, north-west, west, south-west and south-east, as steps (q, r). The order counts. */
const STEPS = [
  [1, 0],
  [1, -1],
  [0, -1],
  [-1, 0],
  [-1, 1],
  [0, 1],
] as const;

const column = (index: number) => index % MAP_COLUMNS;
const rowOf = (index: number) => Math.floor(index / MAP_COLUMNS);

/** The hexes next to one, in the order of STEPS. */
export function neighbours(index: number): number[] {
  const col = column(index);
  const row = rowOf(index);
  const result: number[] = [];
  for (const [q, r] of STEPS) {
    const to = row + r;
    if (to >= 0 && to < MAP_ROWS) {
      const east = col + q + Math.floor(to / 2) - Math.floor(row / 2);
      result.push(to * MAP_COLUMNS + ((east + MAP_COLUMNS) % MAP_COLUMNS));
    }
  }
  return result;
}

/** The fewest steps between two hexes, across the seam if that is shorter. */
export function distance(a: number, b: number): number {
  // In half hexes, so that odd rows can sit half a hex further east.
  let dx = Math.abs(2 * column(a) + (rowOf(a) % 2) - (2 * column(b) + (rowOf(b) % 2)));
  dx = Math.min(dx, 2 * MAP_COLUMNS - dx);
  const dy = Math.abs(rowOf(a) - rowOf(b));
  return dy + Math.floor(Math.max(0, dx - dy) / 2);
}

/** A hex that waits to be expanded. */
interface Open {
  estimate: number;
  distance: number;
  index: number;
}

/** Lower estimate first, then closer to the goal, then further north, then further west. */
const before = (a: Open, b: Open) =>
  (a.estimate - b.estimate || a.distance - b.distance || a.index - b.index) < 0;

/** A binary heap with the first at the top. */
class Heap {
  readonly #items: Open[] = [];

  push(item: Open): void {
    const items = this.#items;
    let at = items.length;
    while (at > 0) {
      const parent = (at - 1) >> 1;
      if (!before(item, items[parent] as Open)) {
        break;
      }
      items[at] = items[parent] as Open;
      at = parent;
    }
    items[at] = item;
  }

  pop(): Open | undefined {
    const items = this.#items;
    const top = items[0];
    const last = items.pop() as Open;
    if (items.length > 0) {
      let at = 0;
      for (let child = 1; child < items.length; child = 2 * at + 1) {
        if (child + 1 < items.length && before(items[child + 1] as Open, items[child] as Open)) {
          child++;
        }
        if (!before(items[child] as Open, last)) {
          break;
        }
        items[at] = items[child] as Open;
        at = child;
      }
      items[at] = last;
    }
    return top;
  }
}

/** Returns every hex on the way, including both ends, or undefined if there is no way. */
export function findPath(
  from: number,
  to: number,
  terrainAt: TerrainAt,
  costs: Costs,
): number[] | undefined {
  if (from === to) {
    return [from];
  }
  const enter = (index: number) => costs[terrainAt(index)] ?? 0;
  if (enter(to) === 0) {
    return undefined; // Otherwise the search would try every reachable hex first.
  }
  const cheapest = Math.min(...costs.filter((cost) => cost > 0));
  const best = new Map([[from, 0]]);
  const previous = new Map<number, number>();
  const open = new Heap();
  const push = (index: number, cost: number) => {
    const rest = distance(index, to);
    open.push({ estimate: cost + rest * cheapest, distance: rest, index });
  };
  push(from, 0);
  for (let next = open.pop(); next; next = open.pop()) {
    const { index, estimate } = next;
    if (index === to) {
      const path = [to];
      for (let at = to; at !== from; ) {
        at = previous.get(at) as number;
        path.push(at);
      }
      return path.reverse();
    }
    const cost = best.get(index) as number;
    if (estimate !== cost + next.distance * cheapest) {
      continue; // A cheaper way here was found and expanded since this was added.
    }
    for (const neighbour of neighbours(index)) {
      const step = enter(neighbour);
      if (step === 0 || cost + step >= (best.get(neighbour) ?? Number.POSITIVE_INFINITY)) {
        continue;
      }
      best.set(neighbour, cost + step);
      previous.set(neighbour, index);
      push(neighbour, cost + step);
    }
  }
  return undefined;
}

import type { MatchStore } from "../net/matchStore";
import type { View } from "../net/view";
import { placeCentre, shortWay } from "./hex";
import { fetchGeography, type MapSource } from "./mapSource";
import {
  hexIndex,
  type KnownMap,
  MAP_COLUMNS,
  MAP_ROWS,
  NO_OWNER,
  NO_PROVINCE,
  TERRAINS,
  type Town,
  UNKNOWN,
} from "./worldMap";

/** Nations without a seat are numbered from here. A match has at most 16 seats. */
const FIRST_WITHOUT_SEAT = 17;

const COAST = TERRAINS.indexOf("coast");

const placeOf = (index: number) => ({
  column: index % MAP_COLUMNS,
  row: Math.floor(index / MAP_COLUMNS),
});

/**
 * The map of a match: what the player's own view says, and nothing else. The client works out
 * nothing about visibility. It follows the store for as long as the map runs, also over new
 * connections, and shows nothing before the first view.
 */
export class MatchMap {
  readonly #store: Pick<MatchStore, "getState" | "subscribe">;
  readonly #nations = new Map<string, number>([["", NO_OWNER]]);
  readonly #provinces = new Map<string, number>();
  #nextNation = FIRST_WITHOUT_SEAT;

  constructor(store: Pick<MatchStore, "getState" | "subscribe">) {
    this.#store = store;
  }

  /** Gives each nation the number of its seat, which chooses its colour. Call it before the first view. */
  setSeats(seats: readonly { seat_no: number; nation: string | null }[]): void {
    for (const { seat_no, nation } of seats) {
      if (nation) {
        this.#nations.set(nation, seat_no);
      }
    }
  }

  readonly #ownerNumber = (nation: string): number => {
    let number = this.#nations.get(nation);
    if (number === undefined) {
      number = this.#nextNation++;
      this.#nations.set(nation, number);
    }
    return number;
  };

  // A field, so that React can hand it on as it is.
  readonly source: MapSource = async (drawing, signal) => {
    // The view says where towns are. Their names are public, so they come from the file.
    const names = new Map<number, Town>();
    for (const town of (await fetchGeography(signal)).towns) {
      names.set(hexIndex(town.col, town.row), town);
    }
    if (signal.aborted) {
      return;
    }
    let drawn: View | undefined;
    let map: KnownMap | undefined;
    let held = true;
    const update = () => {
      const { view, stale } = this.#store.getState();
      if (view && view !== drawn) {
        if (!map || view.hexes !== drawn?.hexes || view.towns !== drawn.towns) {
          map = this.#toMap(view, names, drawn && map && { view: drawn, map });
          drawing.showMap(map);
        }
        const { tick, nation, units, lastSeen, towns } = view;
        const ownerNumber = this.#ownerNumber;
        const fresh = held;
        drawing.showUnits({ tick, nation, units, lastSeen, towns, ownerNumber, fresh });
        drawn = view;
        held = false;
      }
      if ((stale || !view) && !held) {
        held = true;
        drawing.holdUnits();
      }
    };
    signal.addEventListener("abort", this.#store.subscribe(update), { once: true });
    update();
  };

  /** Turns a view into a map. It reads only the rows that differ from the last one. */
  #toMap(view: View, names: Map<number, Town>, last?: { view: View; map: KnownMap }): KnownMap {
    const size = MAP_COLUMNS * MAP_ROWS;
    const terrain = last ? last.map.terrain.slice() : new Uint8Array(size).fill(UNKNOWN);
    const province = last ? last.map.province.slice() : new Int16Array(size).fill(NO_PROVINCE);
    const owner = last ? last.map.owner.slice() : new Uint8Array(size).fill(NO_OWNER);
    const visible = last ? last.map.visible.slice() : new Uint8Array(size);
    for (const [row, hexes] of view.hexes.entries()) {
      const before = last?.view.hexes[row];
      if (hexes === before) {
        continue;
      }
      for (const [column, hex] of hexes.entries()) {
        if (hex === before?.[column]) {
          continue;
        }
        const index = row * MAP_COLUMNS + column;
        const atSea = hex !== undefined && hex.terrain >= COAST;
        terrain[index] = hex?.terrain ?? UNKNOWN;
        province[index] = !hex || atSea ? NO_PROVINCE : this.#provinceNumber(hex.province);
        owner[index] = hex ? this.#ownerNumber(hex.owner) : NO_OWNER;
        visible[index] = Number(hex?.visible ?? false);
      }
    }
    if (last && view.towns === last.view.towns) {
      return { ...last.map, terrain, province, owner, visible };
    }
    const towns = [...view.towns].map((index) => {
      let town = names.get(index);
      if (!town) {
        const { column, row } = placeOf(index);
        town = { name: "", col: column, row };
        // The same object from now on, because the drawing tells towns apart by that.
        names.set(index, town);
      }
      return town;
    });
    return { terrain, province, owner, visible, towns, home: homeOf(view) };
  }

  #provinceNumber(key: string): number {
    let number = this.#provinces.get(key);
    if (number === undefined) {
      number = this.#provinces.size;
      this.#provinces.set(key, number);
    }
    return number;
  }
}

/** Where the player's towns are: the one that is nearest to all others, or else a unit. */
function homeOf(view: View): KnownMap["home"] {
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

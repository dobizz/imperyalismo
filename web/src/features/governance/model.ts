/** What the governance page and its overlay take from the player's view. */
import { CHOSEN_LOOK, type OverlayArea, type OverlayLook } from "../../game/overlayLooks";
import { MAP_COLUMNS } from "../../game/worldMap";
import type { PlainKey } from "../../i18n";
import { Connection, type ProvinceEconomy } from "../../net/gen/imperyalismo/v1/server_pb";
import type { HexRow, View } from "../../net/view";
import { type Candidate, type Load, type OwnProvince, totalLoad } from "./rules";

export const loadOf = (province: ProvinceEconomy): Load => ({
  base: province.loadBase,
  population: province.loadPopulation,
  distance: province.loadDistance,
  new: province.loadNew,
  culture: province.loadCulture,
});

const hexAt = (view: View, index: number) =>
  view.hexes[Math.floor(index / MAP_COLUMNS)]?.[index % MAP_COLUMNS];

/** The hex of the town of each province whose town the player knows, by the key of the province. */
export function townsOf(view: View): ReadonlyMap<string, number> {
  const towns = new Map<string, number>();
  for (const index of view.towns) {
    const hex = hexAt(view, index);
    if (hex) {
      towns.set(hex.province, index);
    }
  }
  return towns;
}

/** The provinces of the nation whose town is known, which is all of them. */
export function ownProvinces(view: View, towns: ReadonlyMap<string, number>): OwnProvince[] {
  return [...(view.economy?.provinces.values() ?? [])].flatMap((province) => {
    const town = towns.get(province.province);
    const capital = province.connection === Connection.CAPITAL;
    return town === undefined
      ? []
      : [{ province: province.province, town, capital, load: loadOf(province) }];
  });
}

/** The provinces that the player could ask about: not their own, with a town that they know. */
export function candidates(
  view: View,
  towns: ReadonlyMap<string, number>,
): Omit<Candidate, "culture">[] {
  return [...towns].flatMap(([province, town]) =>
    view.economy?.provinces.has(province) ? [] : [{ province, town }],
  );
}

/** The province of a hex that the player could ask about, if it is one. */
export function candidateAt(view: View, index: number): string | undefined {
  const province = hexAt(view, index)?.province;
  return candidates(view, townsOf(view)).find((one) => one.province === province)?.province;
}

/** What the map can be coloured by. */
export type Measure = "load" | "unrest";

/** The three steps of each measure, from best to worst, as the keys of their texts. */
export const STEPS: Record<Measure, readonly [PlainKey, PlainKey, PlainKey]> = {
  load: ["governance.loadUpTo19", "governance.load20To29", "governance.load30OrMore"],
  unrest: ["governance.noUnrest", "governance.unrest1To49", "governance.unrest50OrMore"],
};

export function stepOf(measure: Measure, province: ProvinceEconomy): 0 | 1 | 2 {
  if (measure === "load") {
    const load = totalLoad(loadOf(province));
    return load < 20 ? 0 : load < 30 ? 1 : 2;
  }
  return province.unrest === 0 ? 0 : province.unrest < 50 ? 1 : 2;
}

type Columns = ReadonlyMap<string, readonly number[]>;

/**
 * Returns a function that lists the known hexes of each province. It reads only the rows that it has not
 * seen, because a view changes few of them.
 */
export function newHexLister(): (view: View, wanted: ReadonlySet<string>) => Columns {
  const read = new WeakMap<HexRow, Columns>();
  const columnsOf = (row: HexRow) => {
    let columns = read.get(row);
    if (!columns) {
      const found = new Map<string, number[]>();
      for (const [column, hex] of row.entries()) {
        if (hex) {
          const list = found.get(hex.province);
          if (list) {
            list.push(column);
          } else {
            found.set(hex.province, [column]);
          }
        }
      }
      columns = found;
      read.set(row, columns);
    }
    return columns;
  };
  return (view, wanted) => {
    const hexes = new Map<string, number[]>([...wanted].map((province) => [province, []]));
    for (const [row, list] of view.hexes.entries()) {
      const columns = columnsOf(list);
      for (const [province, found] of hexes) {
        for (const column of columns.get(province) ?? []) {
          found.push(row * MAP_COLUMNS + column);
        }
      }
    }
    return hexes;
  };
}

/** What the map should colour: the player's provinces by a measure, and the province chosen for adding. */
export function overlayAreas(
  view: View | null,
  measure: Measure | undefined,
  chosen: string,
  list: ReturnType<typeof newHexLister>,
): OverlayArea[] {
  const economy = view?.economy;
  if (!view || !economy || !measure) {
    return [];
  }
  const looks = new Map<string, OverlayLook>();
  for (const province of economy.provinces.values()) {
    looks.set(province.province, stepOf(measure, province));
  }
  if (chosen && !economy.provinces.has(chosen)) {
    looks.set(chosen, CHOSEN_LOOK);
  }
  const areas: { look: OverlayLook; hexes: number[] }[] = ([0, 1, 2, 3] as const).map((look) => ({
    look,
    hexes: [],
  }));
  for (const [province, hexes] of list(view, new Set(looks.keys()))) {
    areas[looks.get(province) as OverlayLook]?.hexes.push(...hexes);
  }
  return areas.filter((area) => area.hexes.length > 0);
}

export function sameAreas(a: readonly OverlayArea[], b: readonly OverlayArea[]): boolean {
  return (
    a.length === b.length &&
    a.every((area, i) => {
      const other = b[i] as OverlayArea;
      return (
        area.look === other.look &&
        area.hexes.length === other.hexes.length &&
        area.hexes.every((hex, j) => hex === other.hexes[j])
      );
    })
  );
}

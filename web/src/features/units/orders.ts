/**
 * Which orders fit the selected units, and what a place on the map means for them. It only decides what the
 * bar offers: the server has the last word about every order.
 */
import { distance } from "../../game/path";
import { hexIndex, MAP_COLUMNS } from "../../game/worldMap";
import { t } from "../../i18n";
import type { PactKind } from "../../net/gen/imperyalismo/v1/server_pb";
import type { Intention } from "../../net/matchStore";
import type { Unit, View } from "../../net/view";
import type { MilitaryData } from "../military/catalogue";

/** The orders that need a place on the map. */
export type Mode = "move" | "attackMove" | "attack" | "patrol" | "guard" | "embark" | "disembark";

/** Where an order goes: a hex, and the unit on it if the order is about one. */
export interface Target {
  readonly hex: number;
  readonly unit?: bigint;
}

export const hexOf = ({ column, row }: Pick<Unit, "column" | "row">) => hexIndex(column, row);

const placeOf = (hex: number) => ({
  column: hex % MAP_COLUMNS,
  row: Math.floor(hex / MAP_COLUMNS),
});

/** Whether the player's nation is at war with another. */
export function atWar(view: Pick<View, "warfare" | "nation">, nation: string): boolean {
  return (
    view.warfare?.wars.some(
      ({ aggressor, defender }) =>
        (aggressor === view.nation && defender === nation) ||
        (defender === view.nation && aggressor === nation),
    ) ?? false
  );
}

/** Why a declaration of war would only give notice, and how many ticks later the war would start. */
export interface WarNoticeTerms {
  /** The pact in force. Unspecified if the player's nation has broken one a short while ago. */
  readonly kind: PactKind;
  readonly ticks: number;
}

/** The notice that the player's nation owes another before a war, or undefined if war can start at once. */
export function noticeOwed(view: View, nation: string): WarNoticeTerms | undefined {
  const pact = view.obligations?.pacts.find((one) => one.nation === nation);
  const ticks = pact ? pact.noticeTicks || pact.untilTick - view.tick : 0;
  return pact && ticks > 0 ? { kind: pact.kind, ticks } : undefined;
}

/** The units of others on a hex, those of enemies first. */
export function foreignAt(view: View, hex: number): Unit[] {
  const there = [...view.units.values()].filter(
    (unit) => unit.owner !== view.nation && hexOf(unit) === hex,
  );
  return there.sort((a, b) => Number(atWar(view, b.owner)) - Number(atWar(view, a.owner)));
}

/** What the bar offers for the selected units. */
export interface Offers {
  readonly modes: ReadonlySet<Mode>;
  /** The units that a stance can be set for, that can stop, and that can be disbanded. */
  readonly stance: boolean;
  readonly stop: boolean;
  readonly disband: readonly bigint[];
}

export function offersFor(
  view: View,
  selected: ReadonlySet<bigint>,
  { units: types, movement, carries }: MilitaryData,
): Offers {
  const units = [...selected].map((id) => view.units.get(id)).filter((unit) => unit !== undefined);
  const carriers = new Set([...view.units.values()].flatMap(({ aboard }) => aboard ?? []));
  const ashore = units.filter(({ aboard }) => aboard === undefined);
  const ready = ashore.filter(({ routed }) => !routed);
  const fights = ({ type, strength }: Unit) =>
    strength !== undefined && types.get(type)?.class !== "transport";
  const sails = ({ type }: Unit) => movement?.ships.has(type) ?? false;
  const modes = new Set<Mode>();
  if (ready.length > 0) {
    modes.add("move").add("guard");
  }
  if (ready.some(fights)) {
    modes.add("attackMove").add("attack").add("patrol");
  }
  const own = [...view.units.values()].filter(({ owner }) => owner === view.nation);
  if (ready.some((unit) => !sails(unit)) && own.some(({ type }) => carries.has(type))) {
    modes.add("embark");
  }
  if (ready.some(({ id }) => carriers.has(id))) {
    modes.add("disembark");
  }
  return {
    modes,
    stance: ashore.length > 0,
    stop: ready.length > 0,
    disband: ashore.filter(({ id }) => !carriers.has(id)).map(({ id }) => id),
  };
}

/** Why a place does not fit an order, for the player. */
const MISSES: Partial<Record<Mode, string>> = {
  attack: t("units.thereIsNoForeignUnitThat"),
  embark: t("units.thereIsNoShipOfYours"),
};

/** What a click on a hex means for an order, or why it means nothing. */
export function targetAt(
  view: View,
  selected: ReadonlySet<bigint>,
  mode: Mode,
  hex: number,
  carries: MilitaryData["carries"],
): Target | string {
  const own = [...view.units.values()].filter(
    (unit) => unit.owner === view.nation && !selected.has(unit.id) && hexOf(unit) === hex,
  );
  let unit: Unit | undefined;
  if (mode === "attack") {
    [unit] = foreignAt(view, hex);
  } else if (mode === "embark") {
    unit = own.find(({ type }) => carries.has(type));
  } else if (mode === "guard") {
    unit = own.find(({ aboard }) => aboard === undefined);
  }
  const miss = MISSES[mode];
  return unit ? { hex, unit: unit.id } : (miss ?? { hex });
}

/** Something that an order can be given to without the map. */
export interface Choice {
  readonly target: Target;
  readonly name: string;
}

/** What can be chosen from a list for an order, nearest first. */
export function choicesFor(
  view: View,
  selected: ReadonlySet<bigint>,
  mode: Mode,
  carries: MilitaryData["carries"],
  names: {
    unit: (key: string) => string;
    nation: (key: string) => string;
    province: (key: string) => string;
  },
): Choice[] {
  const from = [...selected]
    .map((id) => view.units.get(id))
    .filter((unit) => unit !== undefined)
    .map(hexOf);
  const away = (hex: number) => Math.min(...from.map((start) => distance(start, hex)));
  const load = (ship: bigint) =>
    [...view.units.values()].filter(({ aboard }) => aboard === ship).length;
  const choices: (Choice & { steps: number })[] = [];
  const add = (target: Target, name: string) => {
    const steps = away(target.hex);
    choices.push({
      target,
      name: t("units.away", { name, steps }),
      steps,
    });
  };
  for (const unit of view.units.values()) {
    const { id, owner, type, aboard } = unit;
    const target = { hex: hexOf(unit), unit: id };
    const name = names.unit(type);
    if (mode === "attack") {
      if (owner !== view.nation) {
        add(target, t("units.unitOf", { nation: names.nation(owner), unit: name }));
      }
    } else if (owner === view.nation && !selected.has(id) && aboard === undefined) {
      const places = carries.get(type);
      if (mode === "guard") {
        add(target, name);
      } else if (mode === "embark" && places !== undefined) {
        add(target, t("units.ofPlacesTaken", { name, taken: load(id), places }));
      }
    }
  }
  if (mode !== "attack" && mode !== "embark") {
    for (const hex of view.towns) {
      const { column, row } = placeOf(hex);
      add({ hex }, names.province(view.hexes[row]?.[column]?.province ?? ""));
    }
  }
  return choices.sort((a, b) => a.steps - b.steps);
}

/** The order for some of the units. A patrol goes along the points, and all others go to the target. */
export function intentionFor(
  mode: Mode,
  units: bigint[],
  { hex, unit }: Target,
  points: readonly number[],
): Intention {
  const place = placeOf(hex);
  switch (mode) {
    case "move":
      return { case: "moveUnits", value: { units, ...place } };
    case "attackMove":
      return { case: "moveUnits", value: { units, ...place, attack: true } };
    case "attack":
      return { case: "attackUnit", value: { units, target: unit as bigint } };
    case "patrol":
      return { case: "patrolUnits", value: { units, waypoints: points.map(placeOf) } };
    case "guard":
      return {
        case: "guardUnits",
        value: {
          units,
          ward: unit === undefined ? { case: "hex", value: place } : { case: "unit", value: unit },
        },
      };
    case "embark":
      return { case: "embarkUnits", value: { units, ship: unit as bigint } };
    case "disembark":
      return { case: "disembarkShips", value: { ships: units, ...place } };
  }
}

/** The groups of the player's units that stand together, from north to south. */
export function armiesOf(view: View): { hex: number; units: bigint[] }[] {
  const armies = new Map<number, bigint[]>();
  for (const unit of view.units.values()) {
    if (unit.owner === view.nation && unit.aboard === undefined) {
      const hex = hexOf(unit);
      armies.set(hex, [...(armies.get(hex) ?? []), unit.id]);
    }
  }
  return [...armies].map(([hex, units]) => ({ hex, units })).sort((a, b) => a.hex - b.hex);
}

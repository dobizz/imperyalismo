// Which units are drawn together, and where on their hex. Everything here is pure.
import type { Place } from "./hex";
import classes from "./unitClasses.json";
import { hexIndex } from "./worldMap";

/** The classes that have a sprite of their own, `unit.<class>.idle`. */
export const SPRITES = ["infantry", "ranged", "cavalry", "artillery", "navy", "spy"] as const;
/** A unit whose type has no sprite, such as a civilian. */
export const PLAIN = SPRITES.length;
/** Several kinds of units that have no room of their own on the hex. */
export const MORE = PLAIN + 1;
export const KINDS = MORE + 1;

/** The class of a type of unit, or nothing for a civilian. */
export const classOf = (type: string): string | undefined =>
  (classes as Readonly<Record<string, string>>)[type];

/** Returns the index of the sprite for a type of unit, or PLAIN. */
export function kindOf(type: string): number {
  const name = classOf(type);
  // Merchant ships have a class of their own, but look like ships.
  const sprite = SPRITES.findIndex((known) => known === (name === "transport" ? "navy" : name));
  return sprite < 0 ? PLAIN : sprite;
}

/** A unit in a view, or one that was seen last. */
export interface Drawable extends Place {
  readonly owner: string;
  readonly type: string;
  /** The ship that the unit is aboard, if it is. Such a unit is not drawn. */
  readonly aboard?: bigint;
}

/** A place on a hex, from its middle, in the world. */
export interface Slot {
  x: number;
  y: number;
  size: number;
}

/** Units of one owner and kind on one hex, drawn as one with their number. */
export interface Figure<Unit extends Drawable = Drawable> {
  kind: number;
  /** The number of the nation, as in KnownMap. NO_OWNER for units of several nations. */
  owner: number;
  own: boolean;
  /** At least one. The first says where to draw the figure. */
  units: Unit[];
  slot: Readonly<Slot>;
}

/** Of a figure that has its hex to itself. */
export const ALONE: Slot = { x: 0, y: 0, size: 46 };
/** By the number of figures on a hex. Four fill it; more than that share the last place. */
const SLOTS: readonly (readonly Slot[])[] = [
  [ALONE],
  [
    { x: -15, y: 0, size: 32 },
    { x: 15, y: 0, size: 32 },
  ],
  [
    { x: 0, y: -15, size: 30 },
    { x: -15, y: 13, size: 30 },
    { x: 15, y: 13, size: 30 },
  ],
  [
    { x: 0, y: -21, size: 28 },
    { x: -17, y: 0, size: 28 },
    { x: 17, y: 0, size: 28 },
    { x: 0, y: 21, size: 28 },
  ],
];
/** Around the town, so that it stays visible. Its name begins below the middle. */
const TOWN_SLOTS: readonly Slot[] = [
  { x: 18, y: -13, size: 26 },
  { x: -18, y: -13, size: 26 },
  { x: 0, y: -24, size: 24 },
  { x: 0, y: 24, size: 24 },
];
const PLACES = TOWN_SLOTS.length;

export interface Look {
  /** The key of the player's nation. */
  nation: string;
  /** Returns the number of a nation by its key. */
  ownerNumber: (nation: string) => number;
  /** The hexes with a town, by their index. */
  towns: ReadonlySet<number>;
}

/**
 * Puts units together to figures. `way` tells apart units on one hex that are not drawn in the same
 * place, because they are still on their way there. The player's own units come first on each hex.
 */
export function arrange<Unit extends Drawable>(
  units: Iterable<Unit>,
  { nation, ownerNumber, towns }: Look,
  way: (unit: Unit) => string = () => "",
): Figure<Unit>[] {
  // Which owners and kinds there are on each hex, as numbers that sort in the order of drawing.
  const hexes = new Map<number, Map<number, Unit[]>>();
  for (const unit of units) {
    const hex = hexIndex(unit.column, unit.row);
    const foreign = unit.owner === nation ? 0 : 1;
    const code = (foreign * 256 + ownerNumber(unit.owner)) * KINDS + kindOf(unit.type);
    let groups = hexes.get(hex);
    if (!groups) {
      groups = new Map();
      hexes.set(hex, groups);
    }
    const group = groups.get(code);
    if (group) {
      group.push(unit);
    } else {
      groups.set(code, [unit]);
    }
  }

  const figures: Figure<Unit>[] = [];
  const add = (group: Unit[], look: Omit<Figure, "units">) => {
    const ways = new Map<string, Unit[]>();
    for (const unit of group) {
      const name = way(unit);
      const same = ways.get(name);
      if (same) {
        same.push(unit);
      } else {
        const alone = [unit];
        ways.set(name, alone);
        figures.push({ ...look, units: alone });
      }
    }
  };
  for (const [hex, groups] of hexes) {
    const sorted = [...groups].sort(([a], [b]) => a - b);
    const slots = towns.has(hex)
      ? TOWN_SLOTS
      : (SLOTS[Math.min(sorted.length, PLACES) - 1] as Slot[]);
    const alone = sorted.length > PLACES ? PLACES - 1 : sorted.length;
    for (const [i, [code, group]] of sorted.slice(0, alone).entries()) {
      const owner = Math.floor(code / KINDS);
      add(group, {
        kind: code % KINDS,
        owner: owner % 256,
        own: owner < 256,
        slot: slots[i] as Slot,
      });
    }
    const rest = sorted.slice(alone).flatMap(([, group]) => group);
    add(rest, { kind: MORE, owner: 0, own: false, slot: slots[PLACES - 1] as Slot });
  }
  return figures;
}

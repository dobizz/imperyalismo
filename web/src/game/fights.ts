/**
 * Works out what to mark of the fights, from two views that follow each other. Everything here is pure.
 *
 * It reads the player's own view and nothing else, so it can tell nothing that the view does not. The view
 * names whom the player's own units struck and how those went that are gone. It does not name who struck for
 * others, how a foreign unit went, or that one is routed. So:
 *
 * - a loss of strength is marked on the unit that has it, whoever caused it;
 * - an attack by a unit of the player is marked if the view says so, and never guessed;
 * - one by a foreign unit is a guess. It is marked only if no other unit in view could have struck, of those at
 *   war with the other and in reach of it;
 * - a rout is marked only for the player's own units;
 * - a unit that is gone is marked only if it was the player's own and the view says that it did not go home.
 */
import { OrderKind, UnitEnd } from "../net/gen/imperyalismo/v1/server_pb";
import type { Unit, View } from "../net/view";
import { classOf } from "./figures";
import type { Place } from "./hex";
import { neighbours } from "./path";
import { hexIndex } from "./worldMap";

export type FightEvent =
  | { readonly kind: "rout" | "damage"; readonly unit: bigint }
  | {
      readonly kind: "loss";
      /** It is not on the map any more. */
      readonly unit: bigint;
      /** Where it was. */
      readonly at: Place;
    }
  | {
      readonly kind: "attack";
      readonly unit: bigint;
      readonly target: bigint;
      /** The class of the unit that attacks. */
      readonly by: string;
    };

export type FightView = Pick<View, "nation" | "units" | "warfare" | "strikes" | "lostUnits">;

const hexOf = ({ column, row }: Unit) => hexIndex(column, row);

/** What the view says of a unit does not rule out that it strikes. */
function mayStrike({ type, strength, aboard, routed, order }: Unit): boolean {
  const name = classOf(type);
  const fights = name !== undefined && name !== "transport" && strength !== undefined;
  return fights && !aboard && !routed && order?.kind !== OrderKind.MOVE;
}

const atSea = ({ type }: Unit) => classOf(type) === "navy" || classOf(type) === "transport";

/** Returns what has happened between two views, the rarest first. */
export function fightEvents(before: FightView, after: FightView): FightEvent[] {
  const { units, warfare, nation } = after;
  const wars = warfare?.wars ?? [];
  const hostile = (a: Unit, b: Unit) =>
    wars.some(
      ({ aggressor, defender }) =>
        (aggressor === a.owner && defender === b.owner) ||
        (aggressor === b.owner && defender === a.owner),
    );
  const canHit = (striker: Unit, target: Unit) =>
    mayStrike(striker) && atSea(striker) === atSea(target) && hostile(striker, target);

  const losses: FightEvent[] = [];
  const routs: FightEvent[] = [];
  const attacks: FightEvent[] = [];
  const damage: FightEvent[] = [];
  const hurt: Unit[] = [];
  /** The targets of the attacks that are marked already. */
  const attacked = new Set<bigint>();
  const attack = ({ id, type }: Unit, target: Unit) => {
    attacked.add(target.id);
    attacks.push({ kind: "attack", unit: id, target: target.id, by: classOf(type) as string });
  };

  for (const [id, end] of after.lostUnits) {
    const unit = before.units.get(id);
    if (unit && !unit.aboard && end !== UnitEnd.DISBANDED) {
      losses.push({ kind: "loss", unit: id, at: { column: unit.column, row: unit.row } });
    }
  }
  for (const [id, other] of after.strikes) {
    const [unit, target] = [units.get(id), units.get(other)];
    if (unit && target) {
      attack(unit, target);
    }
  }
  for (const [id, unit] of units) {
    if (unit.aboard) {
      continue; // It is not on the map.
    }
    const last = before.units.get(id);
    if (!last || last === unit || last.owner !== unit.owner || last.type !== unit.type) {
      continue;
    }
    if (unit.routed && !last.routed) {
      routs.push({ kind: "rout", unit: id });
    }
    if (unit.strength !== undefined && unit.strength < (last.strength ?? 0)) {
      damage.push({ kind: "damage", unit: id });
      hurt.push(unit);
    }
  }

  // Hunger takes strength too, so a loss of a unit that is short of supply does not point at an enemy.
  const struck = hurt.filter(({ id, supply }) => !attacked.has(id) && !supply);
  if (struck.length > 0 && wars.length > 0) {
    const strikers = strikersByHex(units);
    for (const unit of struck) {
      const hex = hexOf(unit);
      const able = [hex, ...neighbours(hex)].flatMap((near) =>
        (strikers.get(near) ?? []).filter((striker) => canHit(striker, unit)),
      );
      const [only] = able;
      // The view leaves out some strikes of own units without a word, so one of them that could have done it makes
      // the rest uncertain, and it is not shown as the one either.
      if (only && able.length === 1 && only.owner !== nation) {
        attack(only, unit);
      }
    }
  }
  return [...losses, ...routs, ...attacks, ...damage];
}

function strikersByHex(units: View["units"]): Map<number, Unit[]> {
  const hexes = new Map<number, Unit[]>();
  for (const unit of units.values()) {
    if (mayStrike(unit)) {
      const hex = hexOf(unit);
      const there = hexes.get(hex);
      if (there) {
        there.push(unit);
      } else {
        hexes.set(hex, [unit]);
      }
    }
  }
  return hexes;
}

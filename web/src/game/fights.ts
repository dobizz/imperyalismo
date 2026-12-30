/**
 * Works out what to mark of the fights, from two views that follow each other. Everything here is pure.
 *
 * It reads the player's own view and nothing else, so it can tell nothing that the view does not. The view
 * does not name who struck a unit, how a unit went, or that a foreign one is routed. So:
 *
 * - a loss of strength is marked on the unit that has it, whoever caused it;
 * - an attack is marked only between two units in view that are at war and in reach of each other, if either
 *   the player's own unit has the order to attack the other, or no other unit in view could have struck;
 * - a rout is marked only for the player's own units;
 * - a unit that is gone gets no mark.
 */
import { OrderKind } from "../net/gen/imperyalismo/v1/server_pb";
import type { Unit, View } from "../net/view";
import { classOf } from "./figures";
import { distance, neighbours } from "./path";
import { hexIndex } from "./worldMap";

export type FightEvent =
  | { readonly kind: "rout" | "damage"; readonly unit: bigint }
  | {
      readonly kind: "attack";
      readonly unit: bigint;
      readonly target: bigint;
      /** The class of the unit that attacks. */
      readonly by: string;
    };

export type FightView = Pick<View, "tick" | "nation" | "units" | "warfare">;

/** Ticks between two marks of a unit that goes on attacking: a second, like the rounds of combat. */
const PACE = 5;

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

  const beat = Math.floor(after.tick / PACE) > Math.floor(before.tick / PACE);
  for (const [id, unit] of units) {
    if (unit.aboard) {
      continue; // It is not on the map.
    }
    if (beat && unit.owner === nation && unit.order?.kind === OrderKind.ATTACK) {
      const target = units.get(unit.order.target);
      if (target && canHit(unit, target) && distance(hexOf(unit), hexOf(target)) <= 1) {
        attack(unit, target);
      }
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
      if (able.length === 1) {
        attack(able[0] as Unit, unit);
      }
    }
  }
  return [...routs, ...attacks, ...damage];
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

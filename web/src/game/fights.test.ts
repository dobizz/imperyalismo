import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  OrderKind,
  SupplyStage,
  UnitOrderSchema,
  WarfareSchema,
} from "../net/gen/imperyalismo/v1/server_pb";
import type { Unit } from "../net/view";
import { type FightView, fightEvents } from "./fights";
import { MAP_COLUMNS } from "./worldMap";

const war = (aggressor: string, defender: string) =>
  create(WarfareSchema, { wars: [{ aggressor, defender }] });
const own = (id: bigint, changes: Partial<Unit> = {}): Unit => ({
  ...{ id, column: 20, row: 20, owner: "ming", type: "pikemen" },
  ...{ strength: 8000, fullStrength: 10_000, morale: 900, ...changes },
});
/** The server says less about the units of others. */
const foreign = (id: bigint, changes: Partial<Unit> = {}): Unit => ({
  ...{ id, column: 21, row: 20, owner: "mali", type: "archers", strength: 3, ...changes },
});
const attacking = (target: bigint): Partial<Unit> => ({
  order: create(UnitOrderSchema, { kind: OrderKind.ATTACK, target }),
});
const view = (tick: number, units: Unit[], warfare = war("mali", "ming")): FightView => ({
  ...{ tick, nation: "ming", warfare, units: new Map(units.map((unit) => [unit.id, unit])) },
});
/** What happens when the first units become the second within one round. */
const between = (before: Unit[], after: Unit[], warfare = war("mali", "ming")) =>
  fightEvents(view(11, before, warfare), view(12, after, warfare));
const kinds = (events: ReturnType<typeof between>) => events.map(({ kind }) => kind);

const hit = [own(1n), own(1n, { strength: 7900 })] as const;
const damage = { kind: "damage", unit: 1n };

test("a unit that loses strength is marked, also if nobody is there who could have done it", () => {
  expect(between([hit[0]], [hit[1]])).toEqual([damage]);
  expect(fightEvents(view(11, [hit[0]]), { ...view(12, [hit[1]]), warfare: null })).toEqual([
    damage,
  ]);
  expect(between([foreign(2n)], [foreign(2n, { strength: 2 })])).toEqual([
    { kind: "damage", unit: 2n },
  ]);
});

test.each<[string, Unit[], Unit[]]>([
  ["stays the same", [hit[0]], [hit[0]]],
  ["only loses morale", [own(1n)], [own(1n, { morale: 10 })]],
  ["moves", [own(1n)], [own(1n, { column: 21 })]],
  ["is repaired", [hit[1]], [hit[0]]],
  // Whether it fell or went out of sight is not known.
  ["is gone", [own(1n), foreign(2n, { strength: 1 })], [own(1n)]],
  ["comes into view", [own(1n)], [own(1n), foreign(2n, { strength: 1 })]],
  ["is another one now", [foreign(2n)], [foreign(2n, { type: "lancers", strength: 1 })]],
  ["is aboard a ship", [own(1n)], [own(1n, { strength: 1, routed: true, aboard: 5n })]],
])("nothing is marked if a unit %s", (_, before, after) => {
  expect(between(before, after)).toEqual([]);
});

test("the only enemy in view and in reach is shown as the one that attacks", () => {
  const { unit, target, by } = { unit: 2n, target: 1n, by: "ranged" };
  const attack = { kind: "attack", unit, target, by };
  const enemy = foreign(2n);
  expect(between([hit[0], enemy], [hit[1], enemy])).toEqual([attack, damage]);
  // Who declared the war makes no difference, and the world is round.
  const west = [own(1n, { column: 0 }), foreign(2n, { column: MAP_COLUMNS - 1 })] as const;
  const after = [own(1n, { column: 0, strength: 1 }), west[1]];
  expect(between([...west], after, war("ming", "mali"))).toEqual([attack, damage]);
  // Between two other nations it is the same.
  const third = foreign(3n, { owner: "siam", column: 22 });
  expect(
    between([enemy, third], [enemy, { ...third, strength: 2 }], war("siam", "mali")),
  ).toMatchObject([{ kind: "attack", unit: 2n, target: 3n }, { kind: "damage" }]);
});

test.each<[string, Unit[]]>([
  ["two enemies could have done it", [foreign(2n), foreign(3n, { column: 19 })]],
  ["the enemy is too far away", [foreign(2n, { column: 22 })]],
  ["the other nation is not at war", [foreign(2n, { owner: "siam" })]],
  ["the enemy is a civilian", [foreign(2n, { type: "settlers", strength: undefined })]],
  ["the enemy is a merchant ship", [foreign(2n, { type: "merchant_ships" })]],
  ["the enemy is a ship and the unit is not", [foreign(2n, { type: "frigates" })]],
])("nobody is shown as attacking if %s", (_, others) => {
  expect(between([hit[0], ...others], [hit[1], ...others])).toEqual([damage]);
});

test("a unit that is short of supply may have lost strength to hunger", () => {
  const hungry = { ...hit[1], supply: SupplyStage.STARVING };
  expect(between([hit[0], foreign(2n)], [hungry, foreign(2n)])).toEqual([damage]);
});

test("own units that flee or only march are not shown as attacking", () => {
  const enemies = [foreign(2n), foreign(2n, { strength: 2 })] as const;
  const marching = create(UnitOrderSchema, { kind: OrderKind.MOVE });
  for (const changes of [{ routed: true }, { order: marching }]) {
    const unit = own(1n, changes);
    expect(kinds(between([unit, enemies[0]], [unit, enemies[1]]))).toEqual(["damage"]);
  }
  expect(kinds(between([own(1n), enemies[0]], [own(1n), enemies[1]]))).toEqual([
    "attack",
    "damage",
  ]);
});

test("an own unit with the order to attack is marked once a round while it reaches its target", () => {
  const units = [own(1n, attacking(2n)), foreign(2n)];
  const at = (from: number, to: number, now = units) => fightEvents(view(from, now), view(to, now));
  const attack = { kind: "attack", unit: 1n, target: 2n, by: "infantry" };
  expect(at(10, 14)).toEqual([]);
  expect(at(14, 15)).toEqual([attack]);
  expect(at(14, 26)).toEqual([attack]);
  expect(at(14, 15, [own(1n, attacking(2n)), foreign(2n, { column: 23 })])).toEqual([]);
  // The target is out of sight, so there is nothing to point at.
  expect(at(14, 15, [own(1n, attacking(2n))])).toEqual([]);
  expect(at(14, 15, [own(1n, { ...attacking(2n), routed: true }), foreign(2n)])).toEqual([]);
});

test("a target that an order names is not pointed at twice", () => {
  const before = [own(1n, attacking(2n)), foreign(2n)];
  const after = [before[0] as Unit, foreign(2n, { strength: 2 })];
  expect(kinds(fightEvents(view(14, before), view(15, after)))).toEqual(["attack", "damage"]);
});

test("the rout of an own unit is marked once, and comes first", () => {
  const before = [own(1n), own(2n, { routed: true, column: 5 })];
  const after = [own(1n, { routed: true, strength: 1 }), own(2n, { routed: true, column: 6 })];
  expect(between(before, after)).toEqual([{ kind: "rout", unit: 1n }, damage]);
});

test("nothing is told of a foreign unit but what the view says", () => {
  // The server never sends these. Should a view have them after all, a rout would still need `routed`.
  const events = between([foreign(2n)], [foreign(2n, { strength: 1, column: 25 })]);
  expect(events).toEqual([{ kind: "damage", unit: 2n }]);
});

test("many units in one fight point only at units of the view", () => {
  const line = (strength: number) =>
    Array.from({ length: 200 }, (_, i) =>
      i % 2
        ? foreign(BigInt(i), { row: i >> 1, strength: Math.ceil(strength / 25) })
        : own(BigInt(i), { row: i >> 1, strength }),
    );
  const events = between(line(100), line(70));
  const ids = new Set(line(70).map(({ id }) => id));
  expect(kinds(events).filter((kind) => kind === "damage")).toHaveLength(200);
  for (const event of events) {
    expect(ids.has(event.unit)).toBe(true);
    expect(event.kind !== "attack" || ids.has(event.target)).toBe(true);
  }
});

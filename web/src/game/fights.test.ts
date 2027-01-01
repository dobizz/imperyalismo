import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  OrderKind,
  SupplyStage,
  UnitEnd,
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
type Told = { strikes?: [bigint, bigint][]; lostUnits?: [bigint, UnitEnd][] };
const view = (
  units: Unit[],
  warfare: FightView["warfare"] = war("mali", "ming"),
  { strikes = [], lostUnits = [] }: Told = {},
): FightView => ({
  ...{ nation: "ming", warfare, units: new Map(units.map((unit) => [unit.id, unit])) },
  ...{ strikes: new Map(strikes), lostUnits: new Map(lostUnits) },
});
/** What happens when the first units become the second, with what the server says of it. */
const between = (
  before: Unit[],
  after: Unit[],
  warfare: FightView["warfare"] = war("mali", "ming"),
  told?: Told,
) => fightEvents(view(before, warfare), view(after, warfare, told));
const kinds = (events: ReturnType<typeof between>) => events.map(({ kind }) => kind);

const hit = [own(1n), own(1n, { strength: 7900 })] as const;
const damage = { kind: "damage", unit: 1n };

test("a unit that loses strength is marked, also if nobody is there who could have done it", () => {
  expect(between([hit[0]], [hit[1]])).toEqual([damage]);
  expect(between([hit[0]], [hit[1]], null)).toEqual([damage]);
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
  ["is a foreign one and gone", [own(1n), foreign(2n, { strength: 1 })], [own(1n)]],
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

test("an own unit is shown as attacking whom the server says that it struck", () => {
  const units = [own(1n), foreign(2n), foreign(3n)];
  const told = { strikes: [[1n, 3n]] as [bigint, bigint][] };
  const attack = { kind: "attack", unit: 1n, target: 3n, by: "infantry" };
  // Also if the target has lost less than a quarter, which does not show.
  expect(between(units, units, undefined, told)).toEqual([attack]);
  const after = [own(1n), foreign(2n), foreign(3n, { strength: 2 })];
  expect(between(units, after, undefined, told)).toEqual([attack, { kind: "damage", unit: 3n }]);
  // What is not in the view cannot be pointed at.
  expect(between(units, [own(1n)], undefined, told)).toEqual([]);
});

test("nobody guesses that an own unit attacked", () => {
  const units = [own(1n, attacking(2n)), foreign(2n)];
  expect(between(units, units)).toEqual([]);
  const after = [units[0] as Unit, foreign(2n, { strength: 2 })];
  expect(kinds(between(units, after))).toEqual(["damage"]);
  // It may have struck without the server saying so. So another one that is there is not certain either.
  const third = foreign(3n, { owner: "siam", column: 22 });
  const wars = create(WarfareSchema, {
    wars: [
      { aggressor: "mali", defender: "ming" },
      { aggressor: "mali", defender: "siam" },
    ],
  });
  expect(kinds(between([...units, third], [...after, third], wars))).toEqual(["damage"]);
});

test("an own unit that is gone is marked where it was, unless it was sent home", () => {
  const at = { column: 20, row: 20 };
  const gone = (end: UnitEnd, unit = own(1n)) =>
    between([unit], [], undefined, { lostUnits: [[1n, end]] });
  for (const end of [UnitEnd.FELL, UnitEnd.STARVED, UnitEnd.WENT_DOWN]) {
    expect(gone(end)).toEqual([{ kind: "loss", unit: 1n, at }]);
  }
  expect(gone(UnitEnd.DISBANDED)).toEqual([]);
  // It was not on the map, and its ship has the mark.
  expect(gone(UnitEnd.WENT_DOWN, own(1n, { aboard: 5n }))).toEqual([]);
  expect(between([own(1n)], [])).toEqual([]);
  // The unit came and went between two views.
  expect(between([], [], undefined, { lostUnits: [[1n, UnitEnd.FELL]] })).toEqual([]);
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

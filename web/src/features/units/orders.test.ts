import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import { TERRAINS } from "../../game/worldMap";
import {
  ObligationsSchema,
  PactKind,
  ViewSnapshotSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { fromSnapshot, type Unit, type View } from "../../net/view";
import { newMilitaryData } from "../military/catalogue";
import {
  armiesOf,
  atWar,
  choicesFor,
  foreignAt,
  intentionFor,
  type Mode,
  noticeOwed,
  offersFor,
  targetAt,
} from "./orders";

const DATA = newMilitaryData({
  units: [
    { key: "archers", name: "Archers", class: "ranged" },
    { key: "settlers", name: "Settlers" },
    { key: "junks", name: "Junks", class: "navy" },
    { key: "carracks", name: "Carracks", class: "transport" },
  ],
  carries: { carracks: 2 },
  movement: {
    ...{ land_costs: [], sea_costs: [], ships: ["junks", "carracks"] },
    ...{ units_per_order: 10, waypoints_per_order: 8 },
  },
});

const unit = (id: bigint, column: number, type = "archers", more: Partial<Unit> = {}): Unit => ({
  ...{ id, column, row: 0, owner: "ming", type },
  ...(type !== "settlers" && { strength: 1000 }),
  ...more,
});

const view = (units: Unit[], wars: [string, string][] = []): View => ({
  ...fromSnapshot(
    create(ViewSnapshotSchema, {
      nation: "ming",
      hexes: [
        ...[{ column: 0, row: 0, terrain: new Array(9).fill(TERRAINS.indexOf("plains")) }],
        ...[{ column: 0, row: 1, terrain: [TERRAINS.indexOf("plains")], province: "nanjing" }],
      ],
      towns: [{ column: 0, row: 1 }],
      warfare: { wars: wars.map(([aggressor, defender]) => ({ aggressor, defender })) },
    }),
  ),
  units: new Map(units.map((one) => [one.id, one])),
});
const ids = (...list: number[]) => new Set(list.map(BigInt));

test("knows the wars of the player's nation, whoever began them", () => {
  const now = view(
    [],
    [
      ["ming", "mali"],
      ["korea", "ming"],
      ["spain", "france"],
    ],
  );
  expect(["mali", "korea", "spain"].map((nation) => atWar(now, nation))).toEqual([
    true,
    true,
    false,
  ]);
  expect(atWar({ ...now, warfare: null }, "mali")).toBe(false);
});

test("a pact, or one that was broken a short while ago, owes a notice of war", () => {
  const now = {
    ...view([]),
    tick: 100,
    obligations: create(ObligationsSchema, {
      pacts: [
        { nation: "mali", kind: PactKind.ALLIANCE, noticeTicks: 50 },
        { nation: "korea", untilTick: 130 },
        { nation: "spain", untilTick: 100 },
      ],
    }),
  };
  expect(noticeOwed(now, "mali")).toEqual({ kind: PactKind.ALLIANCE, ticks: 50 });
  expect(noticeOwed(now, "korea")).toEqual({ kind: PactKind.UNSPECIFIED, ticks: 30 });
  expect(noticeOwed(now, "spain")).toBeUndefined();
  expect(noticeOwed(now, "france")).toBeUndefined();
  expect(noticeOwed({ ...now, obligations: null }, "mali")).toBeUndefined();
});

test("names foreign units on a hex, those of enemies first", () => {
  const now = view(
    [
      unit(1n, 3),
      unit(2n, 3, "archers", { owner: "korea" }),
      unit(3n, 3, "archers", { owner: "mali" }),
      unit(4n, 4, "archers", { owner: "mali" }),
    ],
    [["ming", "mali"]],
  );
  expect(foreignAt(now, 3).map(({ id }) => id)).toEqual([3n, 2n]);
});

test("offers only what applies to the selected units", () => {
  const now = view([
    unit(1n, 0),
    unit(2n, 0, "settlers"),
    unit(3n, 5, "carracks"),
    unit(4n, 5, "archers", { aboard: 3n }),
    unit(5n, 1, "archers", { routed: true }),
    unit(6n, 6, "junks"),
  ]);
  const offers = (...selected: number[]) => {
    const { modes, ...rest } = offersFor(now, ids(...selected), DATA);
    return { modes: [...modes], ...rest };
  };
  const fights = ["move", "guard", "attackMove", "attack", "patrol"];
  expect(offers(1)).toEqual({
    ...{ modes: [...fights, "embark"], stance: true, stop: true, disband: [1n] },
  });
  expect(offers(2).modes).toEqual(["move", "guard", "embark"]);
  // A transport cannot fight, and with units aboard it cannot be disbanded.
  expect(offers(3)).toEqual({
    ...{ modes: ["move", "guard", "disembark"], stance: true, stop: true, disband: [] },
  });
  expect(offers(4)).toEqual({ modes: [], stance: false, stop: false, disband: [] });
  expect(offers(5)).toEqual({ modes: [], stance: true, stop: false, disband: [5n] });
  expect(offers(6).modes).toEqual(fights);
  expect(offers(9).modes).toEqual([]);
  // Without data the client offers more, and the server refuses what is wrong.
  expect([...offersFor(now, ids(6), newMilitaryData()).modes]).toEqual(fights);
});

test("a hex means a unit for the orders that need one", () => {
  const now = view([
    unit(1n, 0),
    unit(2n, 3, "archers", { owner: "mali" }),
    unit(3n, 5, "carracks"),
    unit(4n, 5, "archers", { aboard: 3n }),
  ]);
  const at = (mode: Mode, hex: number) => targetAt(now, ids(1), mode, hex, DATA.carries);
  expect(at("attack", 3)).toEqual({ hex: 3, unit: 2n });
  expect(at("attack", 4)).toMatch("no foreign unit");
  expect(at("embark", 5)).toEqual({ hex: 5, unit: 3n });
  expect(at("embark", 3)).toMatch("no ship of yours");
  expect(at("guard", 5)).toEqual({ hex: 5, unit: 3n });
  expect(at("guard", 0)).toEqual({ hex: 0 }); // The unit itself is no ward.
  expect(at("move", 5)).toEqual({ hex: 5 });
});

test("lists what an order can be given to, nearest first", () => {
  const now = view([
    unit(1n, 0),
    unit(2n, 3, "archers", { owner: "mali" }),
    unit(3n, 5, "carracks"),
    unit(4n, 5, "archers", { aboard: 3n }),
    unit(5n, 1, "settlers"),
  ]);
  const names = {
    unit: (key: string) => key,
    nation: (key: string) => key.toUpperCase(),
    province: (key: string) => key,
  };
  const list = (mode: Mode, now: View) =>
    choicesFor(now, ids(1), mode, DATA.carries, names).map(({ name }) => name);
  expect(list("attack", now)).toEqual(["MALI: archers, 3 hexes away"]);
  expect(list("embark", now)).toEqual(["carracks, 1 of 2 places taken, 5 hexes away"]);
  expect(list("guard", now)).toEqual([
    "settlers, 1 hex away",
    "nanjing, 1 hex away",
    "carracks, 5 hexes away",
  ]);
  expect(list("move", now)).toEqual(["nanjing, 1 hex away"]);
  expect(list("move", { ...now, hexes: [] })).toEqual([", 1 hex away"]);
});

test("writes the order of each kind", () => {
  const units = [1n];
  const place = { column: 2, row: 1 };
  const target = { hex: 362, unit: 7n };
  const sent = (mode: Mode, to: Parameters<typeof intentionFor>[2] = target) =>
    intentionFor(mode, units, to, [1, 361]);
  expect(sent("move")).toEqual({ case: "moveUnits", value: { units, ...place } });
  expect(sent("attackMove").value).toEqual({ units, ...place, attack: true });
  expect(sent("attack")).toEqual({ case: "attackUnit", value: { units, target: 7n } });
  expect(sent("patrol").value).toEqual({
    units,
    waypoints: [
      { column: 1, row: 0 },
      { column: 1, row: 1 },
    ],
  });
  expect(sent("guard").value).toEqual({ units, ward: { case: "unit", value: 7n } });
  expect(sent("guard", { hex: 362 }).value).toEqual({ units, ward: { case: "hex", value: place } });
  expect(sent("embark")).toEqual({ case: "embarkUnits", value: { units, ship: 7n } });
  expect(sent("disembark")).toEqual({ case: "disembarkShips", value: { ships: units, ...place } });
});

test("an army is what stands on one hex", () => {
  const now = view([
    unit(1n, 5),
    unit(2n, 1),
    unit(3n, 5),
    unit(4n, 5, "archers", { aboard: 3n }),
    unit(5n, 0, "archers", { owner: "mali" }),
  ]);
  expect(armiesOf(now)).toEqual([
    { hex: 1, units: [2n] },
    { hex: 5, units: [1n, 3n] },
  ]);
});

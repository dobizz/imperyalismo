import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  ObligationsSchema,
  SupplyStage,
  UnitEnd,
  WarfareSchema,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Unit, View } from "../../net/view";
import { economy, province } from "../economy/testEconomy";
import { governedView, hexOf } from "../governance/testGovernance";
import { market } from "../market/testMarket";
import {
  type Alert,
  type Alerts,
  describeAlert,
  dismiss,
  messageAlerts,
  NO_ALERTS,
  nextAlerts,
} from "./alerts";
import { blockade, occupation, siege } from "./testMilitary";

const NOBODY = new Set<bigint>();
const base: View = { ...governedView(), tick: 100 };
const unit = (id: bigint, column: number, more: Partial<Unit> = {}): Unit => ({
  ...{ id, column, row: 50, owner: "austria", type: "archers", strength: 1000 },
  ...more,
});
const army = (...units: Unit[]) => new Map(units.map((one) => [one.id, one]));
const wars = (...list: [string, string][]) =>
  create(WarfareSchema, { wars: list.map(([aggressor, defender]) => ({ aggressor, defender })) });

/** The alerts after some views in a row. */
const after = (views: Partial<View>[], gone = NOBODY, first: Alerts = NO_ALERTS): Alerts => {
  let alerts = first;
  let before = base;
  for (const changes of views) {
    const now = { ...before, ...changes };
    alerts = nextAlerts(alerts, before, now, gone);
    before = now;
  }
  return alerts;
};
const words = ({ list }: Alerts, place = "Graz") =>
  list.map((alert) => describeAlert(alert, place, (key) => key.toUpperCase()));

test("nothing is news in a view that changes nothing", () => {
  expect(after([{}, { tick: 101 }])).toBe(NO_ALERTS);
  expect(after([{ units: army(unit(1n, 1)) }, { units: army(unit(1n, 2)) }])).toBe(NO_ALERTS);
});

test("tells of units that are hit, those near each other as one fight", () => {
  const units = army(unit(1n, 1), unit(2n, 3), unit(3n, 40));
  const hit = (...ids: bigint[]) =>
    new Map(
      [...units].map(([id, one]) => [id, ids.includes(id) ? { ...one, strength: 900 } : one]),
    );
  const alerts = after([{ units }, { units: hit(1n) }, { units: hit(1n, 2n), tick: 110 }]);
  expect(words(alerts)).toEqual(["2 of your units are under attack near Graz."]);
  expect(alerts.list[0]).toMatchObject({ id: 1, until: 260 });
  const again = after([
    { units },
    { units: hit(3n) },
    { units: hit(1n, 3n) },
    { units },
    { units: hit(1n) },
  ]);
  expect(again.list.map(({ units }) => units)).toEqual([[3n], [1n]]);
  const more = after([{ units }, { units: hit(1n, 3n) }]);
  expect(words(more, "")).toEqual([
    "One of your units is under attack.",
    "One of your units is under attack.",
  ]);
  // Foreign units and civilians have nothing to tell.
  const others = army(unit(1n, 1, { owner: "bavaria" }));
  const weaker = army(unit(1n, 1, { owner: "bavaria", strength: 1 }));
  expect(after([{ units: others }, { units: weaker }])).toBe(NO_ALERTS);
  const { strength: _, ...civilian } = unit(1n, 1);
  expect(after([{ units: army(civilian) }, { units: army({ ...civilian, column: 2 }) }])).toBe(
    NO_ALERTS,
  );
});

test("a starving unit that grows weaker is under attack only with an enemy next to it", () => {
  const hungry = { supply: SupplyStage.STARVING };
  const weak = unit(1n, 1, { ...hungry, strength: 900 });
  const start = { units: army(unit(1n, 1, hungry)), warfare: wars(["austria", "bavaria"]) };
  const enemy = (column: number) => unit(9n, column, { owner: "bavaria" });
  expect(after([start, { units: army(weak) }])).toEqual(NO_ALERTS);
  expect(after([start, { units: army(weak, enemy(5)) }])).toEqual(NO_ALERTS);
  expect(after([start, { units: army(weak, enemy(2)) }]).list).toHaveLength(1);
  const peace = { units: army(weak, enemy(2)), warfare: null };
  expect(after([{ ...start, warfare: null }, peace])).toEqual(NO_ALERTS);
});

test("tells of units that are lost, but not of those that the player disbands", () => {
  const units = army(unit(1n, 1), unit(2n, 2), unit(3n, 3));
  expect(words(after([{ units }, { units: army(unit(3n, 3)) }]))).toEqual([
    "You have lost 2 units near Graz.",
  ]);
  expect(words(after([{ units }, { units: army() }], new Set([1n, 2n])), "")).toEqual([
    "You have lost a unit.",
  ]);
});

test.each([
  [
    UnitEnd.FELL,
    "2 of your units have fallen in fights",
    "One of your units has fallen in a fight",
  ],
  [
    UnitEnd.STARVED,
    ...["2 of your units have starved", "One of your units has starved"],
    ...[
      ", because they were out of supply for too long",
      ", because it was out of supply for too long",
    ],
  ],
  [
    UnitEnd.WENT_DOWN,
    ...["2 of your units went down", "One of your units went down"],
    ...[" with the ships that carried them", " with the ship that carried it"],
  ],
])("says how units were lost if the view does: %s", (end, many, one, more = "", less = "") => {
  const units = army(unit(1n, 1), unit(2n, 2));
  const gone = (...ids: bigint[]) => ({
    units: new Map([...units].filter(([id]) => !ids.includes(id))),
    lostUnits: new Map(ids.map((id) => [id, end])),
  });
  const two = after([{ units }, gone(1n, 2n)]);
  expect(words(two)).toEqual([`${many} near Graz${more}.`]);
  expect(words(two, "")).toEqual([`${many}${more}.`]);
  // The server knows better than the orders of the player: the unit was gone before it could be sent home.
  const alone = after([{ units }, gone(1n)], new Set([1n]));
  expect(words(alone)).toEqual([`${one} near Graz${less}.`]);
  expect(words(alone, "")).toEqual([`${one}${less}.`]);
});

test("units that went in different ways are told apart, and one that was sent home is not told", () => {
  const units = army(unit(1n, 1), unit(2n, 1), unit(3n, 1), unit(4n, 1));
  const lostUnits = new Map([
    [1n, UnitEnd.FELL],
    [2n, UnitEnd.STARVED],
    [3n, UnitEnd.DISBANDED],
  ]);
  const { list } = after([{ units }, { units: army(), lostUnits }]);
  expect(list.map(({ kind, units }) => [kind, units])).toEqual([
    ["fallen", [1n]],
    ["starved", [2n]],
    ["losses", [4n]],
  ]);
});

test("tells of sieges of the player's towns, not of the player's own sieges", () => {
  const sieges = new Map([
    ["a", siege({ province: "graz", besieger: "bavaria" })],
    ["b", siege({ province: "linz", besieger: "austria" })],
  ]);
  const alerts = after([{ sieges }, { sieges: new Map(sieges) }]);
  expect(words(alerts)).toEqual(["BAVARIA besieges Graz."]);
  expect(alerts.list[0]?.hex).toBe(hexOf("graz"));
});

test("tells of blockades of the player's ports, not of the player's own", () => {
  const blockades = [blockade("graz", "bavaria"), blockade("linz", "austria")];
  const alerts = after([{ blockades }, { blockades: [...blockades] }, { blockades: [] }]);
  expect(words(alerts)).toEqual(["BAVARIA blockades the port of Graz."]);
  expect(alerts.list[0]).toMatchObject({ hex: hexOf("graz"), province: "graz" });
});

test("tells of cargo that is captured, once for each raid", () => {
  const raid = (number: number, more = {}) => ({ number, good: "tea", amount: 1n, ...more });
  const old = raid(1, { lost: true, raider: "mali" });
  const quiet = market({ raids: [old] });
  expect(after([{ market: quiet }])).toBe(NO_ALERTS); // There was no market to compare with.
  const now = market({
    raids: [old, raid(2, { lost: true, raider: "bavaria" }), raid(3, { lost: true }), raid(4)],
  });
  expect(words(after([{ market: quiet }, { market: now }, { market: { ...now } }]))).toEqual([
    "BAVARIA has captured cargo on its way to you.",
    "An unknown fleet has captured cargo on its way to you.",
    "Your ships have captured cargo.",
  ]);
  expect(words(after([{ market: market() }, { market: quiet }]))).toHaveLength(1);
});

test("tells of towns that fall and of those that are free again", () => {
  const taken = occupation({ province: "linz", nation: "bavaria", occupying: true });
  const lost = occupation({ province: "graz", nation: "bavaria" });
  const held = {
    occupations: new Map([
      ["linz", taken],
      ["graz", lost],
    ]),
  };
  const none = { occupations: new Map() };
  expect(words(after([held]))).toEqual([
    "Graz: the town has fallen to you.",
    "Graz: the town has fallen to BAVARIA.",
  ]);
  expect(words(after([held, none])).slice(2)).toEqual([
    "Graz: you no longer hold the town.",
    "Graz: the town is yours again.",
  ]);
  // Another transfer tick is no news, but another occupier is.
  const later = new Map([["graz", { ...lost, transferTick: 9 }]]);
  const first = { occupations: new Map([["graz", lost]]) };
  expect(after([first, { occupations: later }]).list).toHaveLength(1);
  const other = new Map([["graz", { ...lost, nation: "france" }]]);
  expect(after([first, { occupations: other }]).list).toHaveLength(2);
});

test("a province that changes hands is one piece of news and not two", () => {
  const graz = province({ province: "graz" });
  const linz = province({ province: "linz" });
  const held = {
    economy: economy({ provinces: [graz] }),
    occupations: new Map([
      ["linz", occupation({ province: "linz", nation: "bavaria", occupying: true })],
      ["graz", occupation({ province: "graz", nation: "bavaria" })],
    ]),
  };
  const before = { ...base, ...held };
  const now = { ...before, economy: economy({ provinces: [linz] }), occupations: new Map() };
  expect(words(nextAlerts(NO_ALERTS, before, now, NOBODY), "Linz")).toEqual([
    "Linz belongs to your nation now.",
    "Linz no longer belongs to your nation.",
  ]);
  // Without an economy, before or after, there is nothing to compare.
  expect(nextAlerts(NO_ALERTS, { ...before, economy: null }, before, NOBODY)).toBe(NO_ALERTS);
  const gone = nextAlerts(NO_ALERTS, before, { ...now, economy: null }, NOBODY);
  expect(gone.list.map(({ kind }) => kind)).toEqual(["townLeft"]);
});

test("tells of wars that others declare on the player", () => {
  const alerts = after([
    { warfare: wars(["austria", "france"], ["spain", "mali"], ["bavaria", "austria"]) },
    { warfare: wars(["bavaria", "austria"]) },
    { warfare: null },
  ]);
  expect(words(alerts)).toEqual(["BAVARIA has declared war on you."]);
  expect(alerts.list[0]?.hex).toBeUndefined();
});

test("tells of notices of war that others give the player, once", () => {
  const notices = (...list: { nation: string; given?: boolean }[]) => ({
    obligations: create(ObligationsSchema, { notices: list }),
  });
  const alerts = after([
    notices({ nation: "bavaria" }, { nation: "mali", given: true }),
    notices({ nation: "bavaria" }),
    { obligations: null },
  ]);
  expect(words(alerts)).toEqual(["BAVARIA has given you notice of war."]);
});

test("what has been dismissed stays away until it is over, and all of it ends", () => {
  const units = army(unit(1n, 1));
  const weaker = (strength: number) => ({ units: army(unit(1n, 1, { strength })) });
  const start = after([{ units }, weaker(900)]);
  const away = dismiss(dismiss(start, 1), 99);
  const before = { ...base, ...weaker(900) };
  const again = nextAlerts(away, before, { ...before, ...weaker(800), tick: 200 }, NOBODY);
  expect(again.list).toEqual([expect.objectContaining({ id: 1, dismissed: true, until: 350 })]);
  const later = { ...before, tick: 350 };
  expect(nextAlerts(again, before, later, NOBODY).list).toEqual([]);
});

test("only a few are kept: skirmishes go first, then the oldest", () => {
  const list: Alerts["list"] = ["a", "b", "c", "d", "e"].map((province, i) => ({
    ...{ kind: "siege", province, units: [], id: i + 1, until: 999, dismissed: false },
  }));
  const war = { ...base, warfare: wars(["bavaria", "austria"]) };
  const kept = (list: Alerts["list"]) =>
    nextAlerts({ list, next: 6 }, base, war, NOBODY).list.map(({ id }) => id);
  expect(kept(list)).toEqual([2, 3, 4, 5, 6]);
  expect(kept(list.with(2, { ...list[2], kind: "attack" } as Alerts["list"][number]))).toEqual([
    1, 2, 4, 5, 6,
  ]);
  expect(kept(list.with(3, { ...list[3], dismissed: true } as Alerts["list"][number]))).toEqual([
    1, 2, 3, 5, 6,
  ]);
});

test("messages of one nation are one alert, which stays away once dismissed and goes before others", () => {
  let alerts = messageAlerts(NO_ALERTS, ["mali", "japan", "mali"], 10);
  expect(alerts.list.map(({ kind, nation }) => [kind, nation])).toEqual([
    ["message", "mali"],
    ["message", "japan"],
  ]);
  expect(describeAlert(alerts.list[0] as Alert, "", (key) => key)).toBe("mali has written to you.");
  alerts = messageAlerts(dismiss(alerts, 1), ["mali"], 20);
  expect(alerts.list).toHaveLength(2);
  expect(alerts.list[0]?.dismissed).toBe(true);
  expect(messageAlerts(alerts, [], 30)).toBe(alerts);
  const many = messageAlerts(NO_ALERTS, ["a", "b", "c", "d", "e", "f"], 10);
  expect(many.list.map(({ nation }) => nation)).toEqual(["b", "c", "d", "e", "f"]);
});

import { expect, test } from "vitest";
import { DiplomaticCause } from "../../net/gen/imperyalismo/v1/server_pb";
import type { View } from "../../net/view";
import {
  diplomaticView,
  ducats,
  goods,
  OTHER,
  paper,
  SENDER,
  type Sent,
} from "../diplomacy/testDiplomacy";
import { economy } from "../economy/testEconomy";
import { type Alerts, describeAlert, dismiss, NO_ALERTS, nextAlerts } from "./alerts";
import { treatyEvents } from "./treatyAlerts";

type Terms = Parameters<typeof paper>[0];

const see = (treaties: ReturnType<typeof paper>[] = [], changes: Sent = {}) =>
  diplomaticView({ treaties: { treaties }, ...changes });
const none = new Set<string>();
const news = (before: View, now: View, closed = none) =>
  treatyEvents(before, now, closed).map(({ kind, nation }) => `${kind} ${nation}`);
const embassy: Terms = [{ case: "embassy", value: { hours: 24 } }];
const mine = (terms = embassy, changes = {}) => paper(terms, { proposed: true, ...changes });

test("tells of new proposals, and of one that answers the player's own", () => {
  expect(news(see(), see([paper(embassy), mine()]))).toEqual(["proposal mali"]);
  const before = see([mine(), mine(embassy, { nation: "japan" })]);
  const answers = [paper(embassy, { number: 2 }), mine(embassy, { nation: "japan" })];
  expect(news(before, see(answers))).toEqual(["counter mali"]);
  const same = see([paper(embassy)]);
  expect(news(same, { ...same, tick: 301 })).toEqual([]);
});

test("tells what became of the player's own proposals", () => {
  const before = see([mine()]);
  expect(news(before, see([mine(embassy, { signed: true })]))).toEqual(["accepted mali"]);
  expect(news(before, see())).toEqual(["declined mali"]);
  expect(news(before, see([], { tick: 18_000 }))).toEqual(["lapsed mali"]);
  expect(news(before, see(), new Set(["mali 1"]))).toEqual([]);
  const wars = [{ aggressor: "mali", defender: "ming" }];
  expect(news(before, see([], { warfare: { wars } }))).toEqual([]);
});

test("tells of others' proposals only that they lapsed", () => {
  const before = see([paper(embassy)]);
  expect(news(before, see([], { tick: 18_000 }))).toEqual(["missed mali"]);
  expect(news(before, see())).toEqual([]);
  expect(news(see([paper(embassy, { signed: true })]), see())).toEqual([]);
});

test("a treaty that is carried out at once is told from a refusal by what it brings", () => {
  const { finances } = economy();
  const after = (money: bigint, tea = 0n, changes: Sent = {}): View => {
    const own = economy({ stock: [{ good: "tea", amount: tea }] });
    return {
      ...see([], changes),
      economy: { ...own, finances: { ...finances, money: finances.money + money } },
    };
  };
  const gone = (terms: Terms, now: View) => news(see([mine(terms)]), now);
  const swap = [ducats(SENDER, 10_000n), goods(OTHER, "tea", 5_000n)];
  expect(gone(swap, after(0n, 5_000n))).toEqual(["accepted mali"]);
  expect(gone(swap, after(10_000n))).toEqual(["declined mali"]);
  // Taxes of the same tick do not hide it.
  expect(gone(swap, after(500n, 5_000n))).toEqual(["accepted mali"]);
  expect(gone([goods(OTHER, "tea", 5_000n)], after(0n, 4_000n))).toEqual(["accepted mali"]);
  expect(gone([ducats(SENDER, 5_000n)], { ...after(0n), economy: null })).toEqual([
    "accepted mali",
  ]);
  expect(gone([ducats(SENDER, 5_000n, 1)], after(0n))).toEqual(["declined mali"]);
  expect(gone([ducats(SENDER, 5n), ducats(OTHER, 5n)], after(5n))).toEqual(["closed mali"]);
  expect(gone([{ case: "payment", value: { payer: SENDER } }], after(0n))).toEqual(["closed mali"]);
  const teach = (giver: typeof SENDER | typeof OTHER): Terms => [
    { case: "technology", value: { giver, technology: "press" } },
  ];
  expect(gone(teach(SENDER), after(0n))).toEqual(["closed mali"]);
  expect(gone(teach(OTHER), after(0n))).toEqual(["declined mali"]);
  expect(gone(teach(OTHER), after(0n, 0n, { technology: { known: ["press"] } }))).toEqual([
    "accepted mali",
  ]);
  expect(gone(teach(OTHER), { ...after(0n), technology: null })).toEqual(["declined mali"]);
  const war: Sent = { warfare: { wars: [{ aggressor: "ming", defender: "mali" }] } };
  const peace = mine([{ case: "peace", value: {} }]);
  expect(news(see([peace], war), see())).toEqual(["accepted mali"]);
  expect(news(see([peace], war), see([], war))).toEqual(["declined mali"]);
});

const { TREATY_BROKEN } = DiplomaticCause;
const trust = (points: number, own = 0, notice = false): Sent => ({
  relations: [
    { nation: "ming", reputationCauses: own ? [{ cause: TREATY_BROKEN, points: own }] : [] },
    { nation: "mali", causes: points ? [{ cause: TREATY_BROKEN, points }] : [] },
  ],
  ...(notice && { obligations: { notices: [{ nation: "mali", startTick: 900 }] } }),
});

test("tells of a treaty that another nation breaks, unless a war says it", () => {
  const before = see([], trust(0));
  expect(news(before, see([], trust(-60)))).toEqual(["broken mali"]);
  expect(news(see([], trust(-60)), see([], trust(-59)))).toEqual([]);
  expect(news(before, see([], trust(-60, -20)))).toEqual([]);
  expect(news(before, see([], trust(-60, 0, true)))).toEqual([]);
  expect(news(see([], trust(0, 0, true)), see([], trust(-60, 0, true)))).toEqual(["broken mali"]);
  const wars = [{ aggressor: "mali", defender: "ming" }];
  expect(news(before, see([], { ...trust(-60), warfare: { wars } }))).toEqual([]);
});

const words = ({ list }: Alerts) =>
  list.filter(({ dismissed }) => !dismissed).map((alert) => describeAlert(alert, "", String));

test("each kind has its words, and a dismissed one comes back when it happens again", () => {
  const units = new Set<bigint>();
  const before = see();
  const first = see([paper(embassy)]);
  const alerts = nextAlerts(NO_ALERTS, before, first, units);
  expect(words(alerts)).toEqual(["mali has sent you a proposal."]);
  const second = see([paper(embassy), paper(embassy, { number: 2 })]);
  expect(words(nextAlerts(alerts, first, second, units))).toHaveLength(1);
  expect(words(nextAlerts(dismiss(alerts, 1), first, second, units))).toHaveLength(1);

  const calls = [
    { nation: "mali", enemy: "japan", received: true },
    { nation: "japan", enemy: "mali" },
  ];
  const called = see([], { obligations: { calls } });
  const told = nextAlerts(NO_ALERTS, before, called, units);
  expect(words(told)).toEqual(["mali calls you to war."]);
  expect(nextAlerts(told, called, { ...see(), obligations: null }, units)).toBe(told);
  const kinds = [
    "counter",
    "accepted",
    "declined",
    "lapsed",
    "missed",
    "closed",
    "broken",
  ] as const;
  const alert = { nation: "mali", units: [], id: 1, until: 1, dismissed: false };
  expect(kinds.map((kind) => describeAlert({ ...alert, kind }, "", String))).toEqual([
    "mali has answered your proposal with other terms.",
    "mali has accepted your proposal.",
    "mali has declined your proposal.",
    "mali has not answered your proposal in time.",
    "The proposal of mali has lapsed.",
    "Your proposal to mali is closed.",
    "mali has broken a treaty with you.",
  ]);
});

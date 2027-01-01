import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import { t } from "../../i18n";
import {
  CommandResultCode,
  PreviewResultCode,
  RuleAnswer,
  RuleOutcome,
  RulePreviewSchema,
  Stance,
  StandingRuleSchema,
  TreatyTermKind,
  UnitBranch,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Intention } from "../../net/matchStore";
import { sentDiplomacy } from "../diplomacy/testDiplomacy";
import { newCatalogue } from "../economy/catalogue";
import { EMPTY_FORM, type RuleForm, readForm } from "./rules";
import { answer, buy, effect, type SentEffect, type SentKind, train } from "./testOrders";
import {
  describeChain,
  describeNoPreview,
  describeOrdersProblem,
  describeOutcome,
  describePreview,
  risksOf,
  sentence,
} from "./words";

const catalogue = newCatalogue(sentDiplomacy);
const names = { catalogue, nationName: (key: string) => key.toUpperCase() };
const made = (kind: SentKind) => create(StandingRuleSchema, { kind }).kind;
const land = { units: { case: "branch", value: UnitBranch.LAND } } as const;
const sea = { units: { case: "branch", value: UnitBranch.SEA } } as const;
const there = { units: { case: "province", value: "graz" } } as const;
const { ACCEPT, REFUSE, LEAVE } = RuleAnswer;
const { EMBASSY, TRADE_AGREEMENT, NON_AGGRESSION_PACT, DEFENSIVE_PACT, ALLIANCE, PEACE } =
  TreatyTermKind;

type Of<Case> = Extract<SentKind, { case: Case }>["value"];
const proposals = (value: Of<"answerProposals">): SentKind => ({ case: "answerProposals", value });
const calls = (value: Of<"answerCalls">): SentKind => ({ case: "answerCalls", value });

const build = (...steps: [string, number][]): SentKind => ({
  case: "build",
  value: { province: "graz", steps: steps.map(([building, count]) => ({ building, count })) },
});
const farm = { building: "crop_farm", good: "tea", count: 2 };

test.each<[SentKind, string]>([
  [train, "Keep at least 5 artisans in Vienna."],
  [
    { case: "trainWorkers", value: { province: "graz", level: WorkerLevel.MASTER, count: 1 } },
    "Keep at least 1 master in Graz.",
  ],
  [buy, "Buy up to 200 grain at 5 ducats or less each, while the stock is under 500."],
  [
    { case: "sell", value: { good: "tea", quantity: 40_000n, price: 1_500n, stock: 90_000n } },
    "Sell up to 40 tea at 1.5 ducats or more each, while the stock is over 90.",
  ],
  [
    { case: "sell", value: { good: "tea", quantity: 40_000n, price: 1_500n } },
    "Sell up to 40 tea at 1.5 ducats or more each, while there is any.",
  ],
  [build(["sawmill", 1]), "Build in Graz: Sawmill until there is 1."],
  [
    {
      case: "build",
      value: { province: "graz", steps: [farm, { building: "sawmill", count: 1 }] },
    },
    "Build in Graz: Crop farm (tea) until there are 2, then Sawmill until there is 1.",
  ],
  [
    {
      case: "recruit",
      value: { place: { case: "borders", value: true }, unit: "archers", count: 6 },
    },
    "Keep at least 6 units of Archers in each border province.",
  ],
  [
    {
      case: "recruit",
      value: { place: { case: "province", value: "graz" }, unit: "junks", count: 1 },
    },
    "Keep at least 1 unit of Junks in Graz.",
  ],
  [
    { case: "stance", value: { scope: land, stance: Stance.AGGRESSIVE } },
    "Land units have the stance “Aggressive”.",
  ],
  [
    { case: "stance", value: { scope: there, stance: Stance.HOLD } },
    "Military units in Graz have the stance “Hold”.",
  ],
  [
    { case: "fallBack", value: { scope: sea, strengthPercent: 40 } },
    "Warships fall back when they have 40% of their full strength or less.",
  ],
  [{ case: "fallBack", value: { scope: there } }, "Military units in Graz never fall back."],
  [
    proposals({ answer: ACCEPT, relation: 50, terms: [EMBASSY, TRADE_AGREEMENT] }),
    "Accept an embassy or a trade agreement from anybody, when our relation is at least 50.",
  ],
  [
    proposals({ nation: "mali", answer: ACCEPT }),
    "Accept gifts from MALI, when our relation is at least 0.",
  ],
  [
    proposals({ nation: "mali", answer: REFUSE, relation: -20, terms: [PEACE] }),
    "Decline proposals from MALI with peace, when our relation is at most −20.",
  ],
  [
    proposals({ answer: LEAVE, relation: 200 }),
    "Leave all proposals from anybody for me, when our relation is at most 200.",
  ],
  [
    calls({ answer: ACCEPT, relation: 50, attacked: true }),
    "Join wars of anybody in which the caller was attacked, when our relation is at least 50.",
  ],
  [
    calls({ nation: "mali", answer: ACCEPT, relation: 50 }),
    "Join all wars of MALI, when our relation is at least 50.",
  ],
  [
    calls({ nation: "mali", answer: REFUSE, relation: 5 }),
    "Refuse calls from MALI to any war, when our relation is at most 5.",
  ],
  [
    calls({ answer: LEAVE, attacked: true }),
    "Leave calls from anybody to wars in which the caller was attacked for me, when our relation is at most 0.",
  ],
])("a rule reads as a sentence: %#", (kind, words) => {
  expect(sentence(made(kind), names)).toBe(words);
});

test("what is missing is a gap, and a kind that is unknown is said", () => {
  const read = (changes: Partial<RuleForm>) =>
    sentence(readForm({ ...EMPTY_FORM, ...changes }, catalogue).kind, names);
  expect(read({})).toBe("Keep at least … artisans in ….");
  expect(read({ kind: "buy" })).toBe(
    "Buy up to … … at … ducats or less each, while the stock is under ….",
  );
  expect(read({ kind: "build" })).toBe("Build in …: … until there is 1.");
  expect(read({ kind: "recruit" })).toBe("Keep at least … units of … in ….");
  expect(read({ kind: "fallBack", scope: "place", percent: "" })).toBe(
    "Military units in … fall back when they have …% of their full strength or less.",
  );
  expect(sentence(made({ case: "recruit", value: {} }), names)).toContain("in ….");
  expect(sentence({ case: undefined }, names)).toContain("does not know");
});

test("the outcome says since when it has been so", () => {
  const { UNSPECIFIED, RESERVE, DONE } = RuleOutcome;
  expect(describeOutcome({ outcome: UNSPECIFIED, sinceTick: 0 }, 9)).toBe("It has not run yet.");
  expect(describeOutcome({ outcome: RESERVE, sinceTick: 900 }, 65)).toBe(
    "Last run: a reserve stops it (for 1 h 2 min).",
  );
  expect(describeOutcome({ outcome: DONE, sinceTick: 900 }, 3)).toBe(
    "Last run: it gave an order (new).",
  );
  expect(describeOutcome({ outcome: 99 as RuleOutcome, sinceTick: 900 }, 3)).toContain(
    "cannot act",
  );
});

const would = (effects: SentEffect[], outcome = RuleOutcome.DONE, costs: [string, bigint][] = []) =>
  describePreview(
    create(RulePreviewSchema, {
      ...{ on: true, outcome, effects: effects.map(effect) },
      costs: costs.map(([good, amount]) => ({ good, amount })),
    }),
    names,
  );

test.each<[SentEffect, string]>([
  [
    { case: "workers", value: { province: "graz", level: WorkerLevel.ARTISAN, count: 2 } },
    "train 2 artisans in Graz",
  ],
  [
    { case: "offer", value: { buy: true, good: "tea", quantity: 9_000n, price: 1_500n } },
    "offer to buy 9 tea at 1.5 ducats each",
  ],
  [
    { case: "offer", value: { good: "tea", quantity: 9_000n, price: 1_500n } },
    "offer to sell 9 tea at 1.5 ducats each",
  ],
  [{ case: "takenBack", value: {} }, "take its open offer back"],
  [
    { case: "building", value: { province: "graz", building: "crop_farm", good: "tea" } },
    "order a building in Graz: Crop farm (tea)",
  ],
  [
    { case: "units", value: { province: "graz", unit: "archers", count: 1 } },
    "recruit 1 unit of Archers in Graz",
  ],
  [{ case: "stance", value: { stance: Stance.HOLD, units: 4 } }, "give 4 units the stance “Hold”"],
  [{ case: "fallBack", value: { units: 3 } }, "send 3 units to a safe town"],
  [{ case: "proposal", value: { nation: "mali", accepted: true } }, "accept a proposal from MALI"],
  [{ case: "proposal", value: { nation: "mali" } }, "decline a proposal from MALI"],
  [
    { case: "call", value: { caller: "mali", enemy: "japan", joined: true } },
    "join the war of MALI against JAPAN",
  ],
  [
    { case: "call", value: { caller: "mali", enemy: "japan" } },
    "refuse the call of MALI against JAPAN",
  ],
  [{ case: undefined }, "do something that this page does not know"],
])("an effect reads as a part of a sentence: %#", (value, words) => {
  expect(would([value])).toBe(`It would ${words}.`);
});

test("a preview tells the cost, the rest and why nothing happens", () => {
  const recruits: SentEffect = {
    case: "units",
    value: { province: "graz", unit: "archers", count: 1 },
  };
  expect(
    would([recruits], RuleOutcome.DONE, [
      ["", 20_000n],
      ["timber", 1_000n],
    ]),
  ).toBe("It would recruit 1 unit of Archers in Graz. That costs 20 ducats and 1 timber.");
  expect(
    would([{ case: "offer", value: { good: "tea" } }], RuleOutcome.DONE, [["tea", 9_000n]]),
  ).toMatch(/ That sets aside 9 tea\.$/);
  expect(would(new Array<SentEffect>(7).fill(recruits))).toMatch(/, and 2 more like that\.$/);
  expect(would([{ case: "takenBack", value: {} }], RuleOutcome.OFFER_WITHDRAWN)).toBe(
    "It would take its open offer back. For the rest: the stock no longer asks for its offer.",
  );
  expect(would([], RuleOutcome.NO_REFUGE)).toBe(
    "It would do nothing: there is no safe town to fall back to, so the units hold.",
  );
  expect(would([], RuleOutcome.UNSPECIFIED)).toContain("cannot be told now");
  const off = { on: false, outcome: RuleOutcome.UNSPECIFIED, costs: [] };
  expect(describePreview({ ...off, effects: [] }, names)).toBe(
    "It is off, so it would do nothing.",
  );
});

test("rules say what they risk", () => {
  const risks = (kind: SentKind) =>
    risksOf(made(kind))
      .map((risk) => t(risk))
      .join(" ");
  expect(risks(train)).toBe("");
  expect(risks({ case: "recruit", value: { unit: "archers" } })).toContain("march away");
  expect(risks({ case: "stance", value: { scope: land } })).toContain("overrides");
  expect(risks({ case: "fallBack", value: { strengthPercent: 1 } })).toContain("way out");
  expect(risks({ case: "fallBack", value: {} })).toBe("");
  const all = [EMBASSY, NON_AGGRESSION_PACT, DEFENSIVE_PACT, ALLIANCE, PEACE];
  const accepts = risks(proposals({ answer: ACCEPT, terms: all }));
  for (const part of [
    "calls to war",
    "delays a war",
    "An ally sees",
    "gives back",
    "rough figures",
  ]) {
    expect(accepts).toContain(part);
  }
  expect(accepts).toContain("made on purpose");
  expect(risks(proposals({ answer: REFUSE, terms: all }))).toBe("");
  const joins = risks(calls({ answer: ACCEPT }));
  expect(joins).toContain("several nations");
  expect(joins).toContain("starts itself");
  expect(joins).toContain("made on purpose");
  expect(risks(calls({ answer: ACCEPT, attacked: true, nation: "mali" }))).not.toMatch(
    /starts itself|on purpose/,
  );
  expect(risks(calls({ answer: REFUSE }))).toContain("reputation and the pact");
  expect(risks(calls({ answer: LEAVE }))).toBe("");
});

test("only a rule for pacts together with one that joins calls gets the warning", () => {
  const pacts = made(proposals({ answer: ACCEPT, terms: [ALLIANCE] }));
  const joins = made(calls({ answer: ACCEPT }));
  expect(describeChain([pacts, joins])).toContain("with nobody asked");
  expect(describeChain([pacts])).toBe("");
  expect(describeChain([joins, made(train)])).toBe("");
  expect(describeChain([joins, made(proposals({ answer: ACCEPT, terms: [PEACE] }))])).toBe("");
  expect(describeChain([made(calls({ answer: REFUSE })), pacts])).toBe("");
});

test("refusals and missing previews say why", () => {
  const { NOT_ABLE, INVALID_TARGET, RATE_LIMITED } = CommandResultCode;
  const refused = (intention: Intention, code: CommandResultCode) =>
    describeOrdersProblem(intention, { status: "rejected", code, tick: 1 });
  expect(refused({ case: "putRule", value: {} }, NOT_ABLE)).toContain("as many rules");
  expect(refused({ case: "moveRule", value: {} }, INVALID_TARGET)).toContain("gone already");
  expect(refused({ case: "putRule", value: {} }, RATE_LIMITED)).toContain("too many");
  expect(refused({ case: undefined }, INVALID_TARGET)).toBe("The server refused the order.");
  expect(
    describeOrdersProblem({ case: "putRule", value: {} }, { status: "accepted", tick: 1 }),
  ).toBe("");

  expect(describeNoPreview("unanswered")).toContain("no connection");
  expect(describeNoPreview(answer([]))).toBe("");
  expect(describeNoPreview(answer([], 1, PreviewResultCode.BUSY))).toContain("busy");
  expect(describeNoPreview(answer([], 1, PreviewResultCode.FAILED))).toContain("could not");
});

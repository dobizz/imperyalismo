import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  CommandResultCode,
  ContractSchema,
  DiplomaticCause,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { newCatalogue } from "../economy/catalogue";
import { ducats, goods, OTHER, rules, SENDER, sentDiplomacy, term } from "./testDiplomacy";
import {
  describeCause,
  describeContract,
  describeDiplomacyProblem,
  describeHours,
  describeTerm,
  relationWord,
  reputationWord,
  signed,
  withNumber,
} from "./words";

const names = {
  catalogue: newCatalogue(sentDiplomacy),
  nationName: (key: string) => key.toUpperCase(),
};

test("numbers have a sign and, once the limits are known, a word", () => {
  expect([5, -5, 0].map(signed)).toEqual(["+5", "−5", "0"]);
  const words = [200, 100, 20, 19, 0, -19, -20, -99, -100].map((n) => relationWord(n, rules));
  expect(words).toEqual([
    ...["Close", "Close", "Friendly", "Neutral", "Neutral", "Neutral"],
    ...["Strained", "Strained", "Hostile"],
  ]);
  expect([71, 70, 53, 52, 28, 27].map((n) => reputationWord(n, rules))).toEqual([
    ...["Trusted", "Ordinary", "Ordinary", "Doubtful", "Doubtful", "Notorious"],
  ]);
  expect(relationWord(5, undefined) + reputationWord(5, undefined)).toBe("");
  expect([withNumber("Close", "+100"), withNumber("", "+100")]).toEqual(["Close (+100)", "+100"]);
  expect(describeCause(DiplomaticCause.GIFT)).toBe("Gift");
  expect(describeCause(DiplomaticCause.CONDEMNED)).toBe("Condemned by the Congress");
  expect(describeCause(99 as DiplomaticCause)).toBe("Something else");
  expect([1, 36, 24, 48].map(describeHours)).toEqual(["1 hour", "36 hours", "24 hours", "2 days"]);
});

test.each([
  [ducats(SENDER, 5_000n), "give", "5 ducats at once"],
  [goods(OTHER, "tea", 1_500n, 3), "get", "1.5 tea after 3 hours"],
  [{ case: "payment", value: { payer: SENDER } }, "give", "something at once"],
  [
    { case: "technology", value: { giver: OTHER, technology: "press" } },
    "get",
    "the technology Press",
  ],
  [
    {
      case: "subsidy",
      value: { payer: SENDER, asset: { case: "money", value: 1_000n }, everyHours: 1, times: 9 },
    },
    "give",
    "1 ducats every 1 hour, 9 times",
  ],
  [
    {
      case: "loan",
      value: { lender: OTHER, amount: 1_000n, repayment: 2_000n, everyHours: 5, instalments: 4 },
    },
    "get",
    "a loan of 1 ducats, paid back as 2 ducats in 4 instalments, one every 5 hours",
  ],
  [
    { case: "embargo", value: { sender: true, nation: "japan", hours: 24 } },
    "give",
    "no trade with JAPAN for 24 hours",
  ],
  [
    { case: "embargo", value: { other: true, nation: "japan", hours: 24 } },
    "get",
    "no trade with JAPAN for 24 hours",
  ],
  [
    { case: "embargo", value: { sender: true, other: true, nation: "japan", hours: 24 } },
    "both",
    "no trade with JAPAN for 24 hours",
  ],
  [{ case: "embassy", value: { hours: 72 } }, "both", "embassies for 3 days"],
  [
    { case: "tradeAgreement", value: { hours: 72 } },
    "both",
    "a trade agreement with low tariffs for 3 days",
  ],
  [{ case: "peace", value: {} }, "both", "peace"],
  [{ case: "nonAggressionPact", value: { hours: 72 } }, "both", "a non-aggression pact for 3 days"],
  [{ case: "defensivePact", value: { hours: 72 } }, "both", "a defensive pact for 3 days"],
  [{ case: "alliance", value: { hours: 72 } }, "both", "an alliance for 3 days"],
  [
    { case: "vassalage", value: { vassal: SENDER, tributePercent: 20 } },
    "give",
    "your allegiance: you become their vassal and pay them 20% of your taxes every hour. They are called to protect you when somebody declares war on you",
  ],
  [
    { case: "vassalage", value: { vassal: OTHER, tributePercent: 5 } },
    "get",
    "their allegiance: they become your vassal and pay you 5% of their taxes every hour. You are called to protect them when somebody declares war on them",
  ],
  [
    { case: "annexation", value: { vassal: SENDER } },
    "give",
    "your whole nation: all your provinces, goods, money, debts and units. It ends",
  ],
  [
    { case: "annexation", value: { vassal: OTHER } },
    "get",
    "their whole nation: all their provinces, goods, money, debts and units. It ends",
  ],
  [{ case: undefined }, "both", "something that this version of the game does not know"],
] as [Parameters<typeof term>[0], string, string][])(
  "describes a term: %o",
  (value, direction, words) => {
    expect(describeTerm(term(value), names)).toEqual({ direction, words });
  },
);

test("says how a subsidy or loan stands", () => {
  const say = (changes: object) =>
    describeContract(
      create(ContractSchema, { good: "tea", left: 4_000n, instalments: 2, ...changes }),
      "in 5 min",
      names.catalogue,
    );
  expect(say({})).toBe("4 tea left, in 2 instalments, the next in 5 min");
  expect(say({ instalments: 1 })).toMatch("in 1 instalment,");
  expect(say({ lateSinceTick: 5 })).toBe("4 tea left, late");
  expect(say({ defaulted: true, debtorInsolvent: true })).toBe(
    "4 tea left, in default, all of it is due. The borrower is insolvent",
  );
});

test("a refusal names what the reason may be, and other problems are as everywhere", () => {
  const { NOT_ABLE, INVALID_TARGET, RATE_LIMITED } = CommandResultCode;
  const say = (kind: "acceptTreaty" | "breakTreaty", code: CommandResultCode) =>
    describeDiplomacyProblem({ case: kind, value: {} }, { status: "rejected", code, tick: 1 });
  expect(say("acceptTreaty", NOT_ABLE)).toMatch(
    /^The treaty was not signed\. Your nation may lack/,
  );
  expect(say("breakTreaty", INVALID_TARGET)).toMatch("only a debt is left");
  expect(say("breakTreaty", RATE_LIMITED)).toMatch("too many came at once");
  const unknown = describeDiplomacyProblem(
    { case: undefined },
    { status: "rejected", code: NOT_ABLE, tick: 1 },
  );
  expect(unknown).toBe("The nation cannot do that now.");
  const accepted = describeDiplomacyProblem({ case: undefined }, { status: "accepted", tick: 1 });
  expect(accepted).toBe("");
});

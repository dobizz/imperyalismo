import { expect, test } from "vitest";
import { economy } from "../economy/testEconomy";
import {
  addTerm,
  changeNation,
  changeTerm,
  counterDraft,
  EMPTY_DRAFT,
  isShort,
  type Kind,
  kindsFor,
  readTerm,
  removeTerm,
  setAside,
  type TermDraft,
} from "./drafts";
import { ducats, goods, OTHER, rules, SENDER, term } from "./testDiplomacy";

const every: Parameters<typeof term>[0][] = [
  ducats(SENDER, 5_000n),
  goods(OTHER, "tea", 1_500n, 3),
  { case: "technology", value: { giver: OTHER, technology: "press" } },
  {
    case: "subsidy",
    value: { payer: SENDER, asset: { case: "money", value: 1_000n }, everyHours: 1, times: 9 },
  },
  {
    case: "loan",
    value: { lender: SENDER, amount: 1_000n, repayment: 2_000n, everyHours: 5, instalments: 4 },
  },
  { case: "embargo", value: { sender: true, nation: "japan", hours: 24 } },
  { case: "embargo", value: { other: true, nation: "japan", hours: 24 } },
  { case: "embargo", value: { sender: true, other: true, nation: "japan", hours: 24 } },
  { case: "embassy", value: { hours: 72 } },
  { case: "tradeAgreement", value: { hours: 72 } },
  { case: "peace", value: {} },
  { case: "nonAggressionPact", value: { hours: 72 } },
  { case: "defensivePact", value: { hours: 72 } },
  { case: "alliance", value: { hours: 72 } },
  { case: "vassalage", value: { vassal: SENDER, tributePercent: 20 } },
  { case: "vassalage", value: { vassal: OTHER } },
  { case: "annexation", value: { vassal: OTHER } },
];

test("a counter-proposal starts with the same terms", () => {
  const terms = every.map(term);
  const draft = counterDraft("mali", 4, [...terms, term({ case: undefined })]);
  expect(draft).toMatchObject({ nation: "mali", answers: 4, next: terms.length + 2 });
  expect(draft.terms.map((one) => readTerm(one, rules).term)).toEqual(terms);
  // A payment without an asset, which a newer server may send, has to be filled in.
  const odd = counterDraft("mali", 4, [term({ case: "payment", value: { payer: SENDER } })]);
  expect(readTerm(odd.terms[0] as TermDraft, rules).problems).toHaveProperty("amount");
});

test("terms are added, changed and removed", () => {
  let draft = addTerm(EMPTY_DRAFT, "both", "embargo", rules);
  draft = addTerm(draft, "give", "payment", rules);
  expect(draft.terms.map(({ id, hours }) => [id, hours])).toEqual([
    [1, "24"],
    [2, "0"],
  ]);
  expect(addTerm(EMPTY_DRAFT, "both", "embassy", undefined).terms[0]?.hours).toBe("");
  draft = changeTerm(draft, 1, { nation: "japan" });
  expect(changeNation(draft, "mali").terms[0]?.nation).toBe("japan");
  expect(changeNation(draft, "japan")).toMatchObject({
    nation: "japan",
    terms: [{ nation: "" }, {}],
  });
  expect(removeTerm(draft, 1).terms.map(({ id }) => id)).toEqual([2]);
});

test("a treaty has one of each mutual term, and one pact", () => {
  const { terms } = addTerm(
    addTerm(EMPTY_DRAFT, "both", "alliance", rules),
    ...(["both", "peace", rules] as const),
  );
  expect(kindsFor("both", terms)).toEqual(["embassy", "tradeAgreement", "embargo"]);
  expect(kindsFor("both", [])).toHaveLength(7);
  expect(kindsFor("give", terms)).toHaveLength(5);
});

test("a vassalage takes the place of a pact, and an annexation stands alone", () => {
  const vassal = addTerm(EMPTY_DRAFT, "give", "vassalage", rules);
  expect(vassal.terms[0]?.tribute).toBe("10");
  expect(kindsFor("both", vassal.terms)).toEqual(["embassy", "tradeAgreement", "peace", "embargo"]);
  expect(kindsFor("get", vassal.terms)).toHaveLength(5);
  expect(kindsFor("get", []).slice(-2)).toEqual(["vassalage", "annexation"]);
  const { terms } = addTerm(EMPTY_DRAFT, "give", "annexation", rules);
  expect((["give", "get", "both"] as const).flatMap((who) => kindsFor(who, terms))).toEqual([]);
});

const problems = (
  kind: Kind,
  fields: Partial<TermDraft>,
  limits: typeof rules | undefined = rules,
) =>
  readTerm(
    {
      ...{ id: 1, kind, who: "give", good: "", amount: "1", hours: "24", every: "1", times: "1" },
      ...{ repayment: "1", technology: "", nation: "", tribute: "31", ...fields },
    },
    limits,
  ).problems;

test("mistakes are explained by the limits of the server", () => {
  expect(problems("payment", { amount: "x", hours: "169" })).toEqual({
    amount: expect.stringMatching("Write a number"),
    hours: "Write a whole number from 0 to 168.",
  });
  expect(problems("alliance", { hours: "23" })?.hours).toBe("Write a whole number from 24 to 720.");
  expect(problems("vassalage", {})?.tribute).toBe("Write a whole number from 0 to 30.");
  expect(problems("vassalage", { tribute: "101" }, undefined)).toHaveProperty("tribute");
  expect(problems("technology", {})).toEqual({ technology: "Choose a technology." });
  expect(problems("embargo", {})).toEqual({ nation: "Choose a nation." });
  expect(problems("subsidy", { every: "100", times: "8" })).toEqual({
    times: "All of it must fit into 30 days.",
  });
  expect(problems("loan", { amount: "2", repayment: "1" })?.repayment).toBe(
    "At least what is lent, and at most 200% of it.",
  );
  expect(problems("loan", { amount: "2", repayment: "5" })).toHaveProperty("repayment");
  expect(problems("loan", { amount: "2", repayment: "4" })).toBeUndefined();
});

test("without the limits only what makes no sense is refused", () => {
  const free = (kind: Kind, fields: Partial<TermDraft>) => {
    const { problems } = readTerm(
      { ...(addTerm(EMPTY_DRAFT, "give", kind, undefined).terms[0] as TermDraft), ...fields },
      undefined,
    );
    return problems;
  };
  expect(free("embassy", { hours: "x" })).toEqual({ hours: "Write a whole number." });
  expect(free("embassy", { hours: "9999" })).toBeUndefined();
  const loan = { amount: "2", every: "9", times: "999" };
  expect(free("loan", { ...loan, repayment: "1" })).toEqual({
    repayment: "At least what is lent.",
  });
  expect(free("loan", { ...loan, repayment: "9" })).toBeUndefined();
  expect(free("vassalage", { tribute: "100" })).toBeUndefined();
  expect(free("vassalage", { tribute: "101" })).toHaveProperty("tribute");
});

test("sets aside single payments and what is lent, and nothing of the other side", () => {
  const terms = [...every, ducats(SENDER, 1n), goods(SENDER, "tea", 7n)].map(term);
  terms.push(term({ case: "payment", value: { payer: SENDER } }));
  terms.push(term({ case: "loan", value: { lender: OTHER, amount: 9n } }));
  expect(setAside(terms)).toEqual([
    { good: "", amount: 6_001n },
    { good: "tea", amount: 7n },
  ]);
  const own = economy();
  expect(isShort([{ good: "", amount: 1_000_000n }], own)).toBe(false);
  expect(isShort([{ good: "", amount: 1_000_001n }], own)).toBe(true);
  expect(isShort([{ good: "grain", amount: 12_500n }], own)).toBe(false);
  expect(isShort([{ good: "tea", amount: 1n }], own)).toBe(true);
});

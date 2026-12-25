import { create } from "@bufbuild/protobuf";
import { expect, test } from "vitest";
import {
  RuleAnswer,
  Stance,
  type StandingRule,
  StandingRuleSchema,
  TreatyTermKind,
  UnitBranch,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { sentDiplomacy } from "../diplomacy/testDiplomacy";
import { newCatalogue } from "../economy/catalogue";
import { EMPTY_FORM, examples, formOf, goodsOf, KINDS, type RuleForm, readForm } from "./rules";
import { buy, type SentKind, train } from "./testOrders";

const catalogue = newCatalogue(sentDiplomacy);
const land = { units: { case: "branch", value: UnitBranch.LAND } } as const;
const sea = { units: { case: "branch", value: UnitBranch.SEA } } as const;
const there = { units: { case: "province", value: "graz" } } as const;

const steps = [
  { building: "crop_farm", good: "tea", count: 2 },
  { building: "sawmill", good: "", count: 1 },
];
const kinds: SentKind[] = [
  train,
  { case: "trainWorkers", value: { province: "graz", level: WorkerLevel.MASTER, count: 1000 } },
  buy,
  { case: "sell", value: { good: "tea", quantity: 1_000n, price: 1_250n, stock: 0n } },
  { case: "build", value: { province: "vienna", steps } },
  {
    case: "recruit",
    value: { place: { case: "borders", value: true }, unit: "archers", count: 6 },
  },
  {
    case: "recruit",
    value: { place: { case: "province", value: "graz" }, unit: "junks", count: 1 },
  },
  { case: "stance", value: { scope: land, stance: Stance.HOLD } },
  { case: "stance", value: { scope: there, stance: Stance.AGGRESSIVE } },
  { case: "fallBack", value: { scope: sea, strengthPercent: 0 } },
  {
    case: "answerProposals",
    value: {
      nation: "mali",
      answer: RuleAnswer.REFUSE,
      relation: -20,
      terms: [TreatyTermKind.PEACE],
    },
  },
  {
    case: "answerCalls",
    value: { nation: "", answer: RuleAnswer.ACCEPT, relation: 0, attacked: false },
  },
];

test.each(kinds)("a rule $case stays the same through the form", (kind) => {
  const rule: StandingRule = create(StandingRuleSchema, { rule: 7, on: false, kind });
  const form = formOf(rule);
  expect(form).toMatchObject({ rule: 7, on: false, kind: kind.case });
  expect(readForm(form, catalogue, 8)).toEqual({ kind: rule.kind, wrong: {} });
});

test("a kind of a newer server leaves the form empty", () => {
  const rule = create(StandingRuleSchema, { rule: 7, on: true });
  expect(formOf(rule)).toEqual({ ...EMPTY_FORM, rule: 7 });
});

test("an empty form names every field that is missing", () => {
  const wrong = (changes: Partial<RuleForm>) =>
    Object.keys(readForm({ ...EMPTY_FORM, ...changes }, catalogue).wrong);
  expect(KINDS.map((kind) => [kind, wrong({ kind })])).toEqual([
    ["trainWorkers", ["count", "province"]],
    ["buy", ["good", "quantity", "price", "stock"]],
    ["sell", ["good", "quantity", "price", "stock"]],
    ["build", ["building 0", "province"]],
    ["recruit", ["province", "unit", "count"]],
    ...["stance", "fallBack", "answerProposals", "answerCalls"].map((kind) => [kind, []]),
  ]);
  expect(wrong({ kind: "stance", scope: "place" })).toEqual(["place"]);
  const step = { id: 0, building: "crop_farm", good: "", count: "101" };
  expect(wrong({ kind: "build", province: "graz", steps: [step] })).toEqual(["good 0", "count 0"]);
});

test("numbers must be whole and within the limits", () => {
  const relation = (text: string) =>
    readForm({ ...EMPTY_FORM, kind: "answerCalls", relation: text }, catalogue).wrong.relation;
  for (const text of ["-200", "−200", "0", "-0", " 200 "]) {
    expect(relation(text)).toBeUndefined();
  }
  for (const text of ["", "201", "-201", "1.5", "many", "9999999999"]) {
    expect(relation(text)).toBe("Write a whole number from -200 to 200.");
  }
  // Without the data of the server the usual limits apply.
  const form: RuleForm = { ...EMPTY_FORM, kind: "answerCalls", relation: "201" };
  expect(readForm(form, newCatalogue()).wrong.relation).toContain("from -200 to 200");
  const buying: RuleForm = { ...EMPTY_FORM, kind: "buy", good: "tea", quantity: "1.5", price: "1" };
  expect(readForm({ ...buying, stock: "0" }, catalogue).wrong).toEqual({
    ...{ quantity: "Use whole units.", stock: "It must be more than 0." },
  });
});

test("only a building with several goods asks which", () => {
  expect(goodsOf("crop_farm", catalogue)).toEqual(["silk", "tea"]);
  expect(goodsOf("grain_farm", catalogue)).toEqual([]);
  expect(goodsOf("sawmill", catalogue)).toEqual([]);
  expect(goodsOf("tower", catalogue)).toEqual([]);
});

test("the examples are complete rules", () => {
  expect(examples("vienna").map((form) => readForm(form, catalogue).wrong)).toEqual([{}, {}]);
  expect(examples("")).toHaveLength(1);
});

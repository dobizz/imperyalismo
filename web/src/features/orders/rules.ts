/** What the player types for a rule, and the rule that it makes. The server decides what it takes. */
import { create } from "@bufbuild/protobuf";
import { t } from "../../i18n";
import { PutRuleSchema } from "../../net/gen/imperyalismo/v1/client_pb";
import {
  RuleAnswer,
  Stance,
  type StandingRule,
  type TreatyTermKind,
  UnitBranch,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Catalogue } from "../economy/catalogue";
import { parseAmount, parseQuantity, type Typed, toText } from "../market/offers";

/** What a rule wants. */
export type RuleKind = Exclude<StandingRule["kind"], { case: undefined }>;
export type Kind = RuleKind["case"];

export const KINDS: readonly Kind[] = [
  ...(["trainWorkers", "buy", "sell", "build", "recruit"] as const),
  ...(["stance", "fallBack", "answerProposals", "answerCalls"] as const),
];

/** Those of gameplay.md that the server does not send. They only explain, and the server alone decides. */
export const LIMITS = {
  workers: 1000,
  units: 100,
  steps: 10,
  fallBack: 90,
  relation: 200,
} as const;

export interface StepForm {
  /** Tells the steps of a form apart, and says nothing else. */
  readonly id: number;
  readonly building: string;
  readonly good: string;
  readonly count: string;
}

/** The fields of all kinds, so that changing the kind loses nothing. Numbers are as typed. */
export interface RuleForm {
  /** The number of the rule that it replaces, or 0 for a new one. */
  readonly rule: number;
  readonly on: boolean;
  readonly kind: Kind;
  readonly province: string;
  readonly level: WorkerLevel;
  readonly count: string;
  readonly good: string;
  readonly quantity: string;
  readonly price: string;
  readonly stock: string;
  readonly steps: readonly StepForm[];
  /** In each border province, and not in one. */
  readonly borders: boolean;
  readonly unit: string;
  readonly scope: "land" | "sea" | "place";
  /** The province or sea zone of the units, which may be anybody's. */
  readonly place: string;
  readonly stance: Stance;
  readonly percent: string;
  /** Empty for anybody. */
  readonly nation: string;
  readonly answer: RuleAnswer;
  readonly relation: string;
  readonly terms: readonly TreatyTermKind[];
  readonly attacked: boolean;
}

export const EMPTY_FORM: RuleForm = {
  ...{ rule: 0, on: true, kind: "trainWorkers", province: "", level: WorkerLevel.ARTISAN },
  ...{ count: "", good: "", quantity: "", price: "", stock: "" },
  steps: [{ id: 0, building: "", good: "", count: "1" }],
  ...{ borders: false, unit: "", scope: "land", place: "", stance: Stance.DEFENSIVE },
  ...{ percent: "40", nation: "", answer: RuleAnswer.ACCEPT, relation: "50", terms: [] },
  attacked: true,
};

/** Two rules that show what standing orders are for. */
export function examples(province: string): RuleForm[] {
  return [
    { ...EMPTY_FORM, kind: "buy", good: "grain", quantity: "200", price: "5", stock: "500" },
    ...(province ? [{ ...EMPTY_FORM, province, count: "5" }] : []),
  ];
}

/** Puts a rule into the form as it is. */
export function formOf({ rule, on, kind }: Pick<StandingRule, "rule" | "on" | "kind">): RuleForm {
  const form = { ...EMPTY_FORM, rule, on };
  switch (kind.case) {
    case "trainWorkers": {
      const { province, level, count } = kind.value;
      return { ...form, kind: kind.case, province, level, count: String(count) };
    }
    case "buy":
    case "sell": {
      const { good, quantity, price, stock } = kind.value;
      return {
        ...{ ...form, kind: kind.case, good },
        ...{ quantity: toText(quantity), price: toText(price), stock: toText(stock) },
      };
    }
    case "build": {
      const { province, steps } = kind.value;
      const typed = steps.map(({ building, good, count }, id) => ({
        ...{ id, building, good, count: String(count) },
      }));
      return { ...form, kind: kind.case, province, steps: typed };
    }
    case "recruit": {
      const { place, unit, count } = kind.value;
      const province = place.case === "province" ? place.value : "";
      const borders = place.case === "borders";
      return { ...form, kind: kind.case, province, borders, unit, count: String(count) };
    }
    case "stance":
      return { ...form, kind: kind.case, ...scopeOf(kind.value.scope), stance: kind.value.stance };
    case "fallBack": {
      const percent = String(kind.value.strengthPercent);
      return { ...form, kind: kind.case, ...scopeOf(kind.value.scope), percent };
    }
    case "answerProposals": {
      const { nation, answer, relation, terms } = kind.value;
      return { ...form, kind: kind.case, nation, answer, relation: String(relation), terms };
    }
    case "answerCalls": {
      const { nation, answer, relation, attacked } = kind.value;
      return { ...form, kind: kind.case, nation, answer, relation: String(relation), attacked };
    }
    default:
      return form; // A kind of a newer server, which the list does not let the player change.
  }
}

type Scope = Extract<RuleKind, { case: "stance" }>["value"]["scope"];

function scopeOf(scope: Scope): Pick<RuleForm, "scope" | "place"> {
  const units = scope?.units;
  if (units?.case === "province") {
    return { scope: "place", place: units.value };
  }
  return { scope: units?.value === UnitBranch.SEA ? "sea" : "land", place: "" };
}

/** What is wrong with a field, by its name. That of a step ends in its place in the list. */
export type Wrong = Readonly<Partial<Record<string, string>>>;

/** What stands in a rule for a number that is missing or wrong. */
export const NO_NUMBER = Number.NaN;
export const NO_AMOUNT = -1n;

/** Reads a whole number between two others. */
function parseCount(text: string, least: number, most: number): number | string {
  const count = /^[-−]?\d{1,9}$/.test(text.trim())
    ? Number(text.trim().replace("−", "-"))
    : NO_NUMBER;
  return count >= least && count <= most
    ? count + 0
    : t("orders.writeAWholeNumberFromTo", {
        least: String(least),
        most: String(most),
      });
}

/** The goods between which a building that takes them from the land can choose. */
export function goodsOf(building: string, catalogue: Catalogue): string[] {
  const work = catalogue.info(building)?.work ?? [];
  const goods = work
    .filter(({ inputs }) => inputs.length === 0)
    .flatMap(({ outputs }) => outputs.map(({ good }) => good));
  return goods.length > 1 ? goods : [];
}

/** Makes the rule of a form, with gaps for what is missing. It may be sent only if nothing is wrong. */
export function readForm(
  form: RuleForm,
  catalogue: Catalogue,
  slots = LIMITS.units as number,
): { kind: RuleKind; wrong: Wrong } {
  const wrong: Record<string, string> = {};
  const chosen = (field: string, value: string, what: string) => {
    if (!value) {
      wrong[field] = what;
    }
    return value;
  };
  const count = (field: string, text: string, least: number, most: number) => {
    const read = parseCount(text, least, most);
    if (typeof read === "string") {
      wrong[field] = read;
      return NO_NUMBER;
    }
    return read;
  };
  const amount = (field: string, typed: Typed) => {
    if ("wrong" in typed) {
      wrong[field] = typed.wrong;
      return NO_AMOUNT;
    }
    return typed.amount;
  };
  const province = () => chosen("province", form.province, t("orders.aProvince"));
  const scope = () =>
    form.scope === "place"
      ? {
          units: {
            case: "province" as const,
            value: chosen("place", form.place, t("orders.aProvinceOrSeaZone")),
          },
        }
      : {
          units: {
            case: "branch" as const,
            value: form.scope === "sea" ? UnitBranch.SEA : UnitBranch.LAND,
          },
        };
  const about = () => ({
    nation: form.nation,
    answer: form.answer,
    relation: count("relation", form.relation, ...relationLimits(catalogue)),
  });
  function made(): Parameters<typeof create<typeof PutRuleSchema>>[1] {
    const { kind } = form;
    switch (kind) {
      case "trainWorkers": {
        const least = count("count", form.count, 1, LIMITS.workers);
        const value = { province: province(), level: form.level, count: least };
        return { kind: { case: kind, value } };
      }
      case "buy":
      case "sell": {
        const nothing = kind === "sell" && /^0+$/.test(form.stock.trim());
        const value = {
          good: chosen("good", form.good, t("orders.aGood")),
          quantity: amount("quantity", parseQuantity(form.quantity)),
          price: amount("price", parseAmount(form.price)),
          stock: nothing ? 0n : amount("stock", parseAmount(form.stock)),
        };
        return { kind: { case: kind, value } };
      }
      case "build": {
        const steps = form.steps.map(({ building, good, count: text }, i) => {
          const goods = goodsOf(building, catalogue);
          return {
            building: chosen(`building ${i}`, building, t("orders.aBuilding")),
            good: goods.length > 0 ? chosen(`good ${i}`, good, t("orders.aGood")) : good,
            count: count(`count ${i}`, text, 1, slots),
          };
        });
        return { kind: { case: kind, value: { province: province(), steps } } };
      }
      case "recruit": {
        const value = {
          place: form.borders
            ? { case: "borders" as const, value: true }
            : { case: "province" as const, value: province() },
          unit: chosen("unit", form.unit, t("orders.aUnit")),
          count: count("count", form.count, 1, LIMITS.units),
        };
        return { kind: { case: kind, value } };
      }
      case "stance":
        return { kind: { case: kind, value: { scope: scope(), stance: form.stance } } };
      case "fallBack": {
        const strengthPercent = count("percent", form.percent, 0, LIMITS.fallBack);
        return { kind: { case: kind, value: { scope: scope(), strengthPercent } } };
      }
      case "answerProposals":
        return { kind: { case: kind, value: { ...about(), terms: [...form.terms] } } };
      case "answerCalls":
        return { kind: { case: kind, value: { ...about(), attacked: form.attacked } } };
    }
  }
  return { kind: create(PutRuleSchema, made()).kind as RuleKind, wrong };
}

export function relationLimits({ diplomacy }: Catalogue): [number, number] {
  return [
    diplomacy?.relation_minimum ?? -LIMITS.relation,
    diplomacy?.relation_maximum ?? LIMITS.relation,
  ];
}

/** A text that is the same as long as what it describes is. */
export const keyOf = (value: unknown) =>
  JSON.stringify(value, (_, part) => (typeof part === "bigint" ? String(part) : part));

/**
 * What a player writes in the treaty builder, and the terms that it stands for. The server decides
 * everything: the limits here only explain a mistake before it is sent.
 */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { t } from "../../i18n";
import {
  TreatySide,
  type TreatyTerm,
  TreatyTermSchema,
} from "../../net/gen/imperyalismo/v1/treaty_pb";
import type { Economy } from "../../net/view";
import type { Amount } from "../economy/catalogue";
import { parseAmount, toText } from "../market/offers";
import type { DiplomacyRules } from "./catalogue";
import { type Direction, describeHours } from "./words";

export type Kind = NonNullable<TreatyTerm["term"]["case"]>;

/** What is typed or chosen in a term. */
export type Field =
  | "good"
  | "amount"
  | "hours"
  | "every"
  | "times"
  | "repayment"
  | "technology"
  | "nation"
  | "tribute";

/** One term as the player has it. A kind uses only some of the fields. */
export type TermDraft = Readonly<Record<Field, string>> & {
  /** Tells the terms of a draft apart on the screen. */
  readonly id: number;
  readonly kind: Kind;
  /** The column that it stands in. */
  readonly who: Direction;
};

export interface TreatyDraft {
  /** The key of the other nation, or empty. */
  readonly nation: string;
  /** The number of the proposal that this one answers. Missing for a new one. */
  readonly answers?: number;
  readonly terms: readonly TermDraft[];
  /** The ID of the next term. */
  readonly next: number;
}

export const EMPTY_DRAFT: TreatyDraft = { nation: "", terms: [], next: 1 };

const NAMES: Readonly<Record<Kind, string>> = {
  payment: t("diplomacy.moneyOrGoods"),
  technology: t("diplomacy.technology"),
  subsidy: t("diplomacy.subsidy"),
  loan: t("diplomacy.loan"),
  embargo: t("diplomacy.embargo"),
  embassy: t("diplomacy.embassies"),
  tradeAgreement: t("diplomacy.tradeAgreement"),
  peace: t("diplomacy.peace"),
  nonAggressionPact: t("diplomacy.nonAggressionPact"),
  defensivePact: t("diplomacy.defensivePact"),
  alliance: t("diplomacy.alliance"),
  vassalage: t("diplomacy.vassalage"),
  annexation: t("diplomacy.annexation"),
};
export const kindName = (kind: Kind) => NAMES[kind];

const PACTS: readonly Kind[] = ["nonAggressionPact", "defensivePact", "alliance"];
const ONE_SIDED: readonly Kind[] = ["payment", "technology", "subsidy", "loan", "embargo"];
const MUTUAL: readonly Kind[] = ["embassy", "tradeAgreement", "peace", ...PACTS, "embargo"];

/**
 * The kinds that can be added to a column. Of most mutual ones a treaty has one, and of the pacts too, of which a
 * vassalage takes the place. An annexation stands alone, so nothing can be added to one.
 */
export function kindsFor(who: Direction, terms: readonly TermDraft[]): readonly Kind[] {
  const has = (kind: Kind) => terms.some((term) => term.kind === kind);
  if (has("annexation")) {
    return [];
  }
  const bound = [...PACTS, "vassalage" as const].some(has);
  if (who !== "both") {
    const alone: readonly Kind[] = terms.length === 0 ? ["annexation"] : [];
    return [...ONE_SIDED, ...(bound ? [] : ["vassalage" as const]), ...alone];
  }
  return MUTUAL.filter((kind) => kind === "embargo" || !(PACTS.includes(kind) ? bound : has(kind)));
}

const BLANK: Readonly<Record<Field, string>> = {
  ...{ good: "", amount: "", hours: "", every: "", times: "", repayment: "" },
  ...{ technology: "", nation: "", tribute: "" },
};

/** In percent. */
const USUAL_TRIBUTE = "10";

/** Adds a term with what is usual for it. */
export function addTerm(
  draft: TreatyDraft,
  who: Direction,
  kind: Kind,
  rules: DiplomacyRules,
): TreatyDraft {
  const hours = kind === "payment" ? "0" : String(rules?.agreement_hours_minimum ?? "");
  const tribute = kind === "vassalage" ? USUAL_TRIBUTE : "";
  const term: TermDraft = { ...BLANK, id: draft.next, kind, who, hours, tribute };
  return { ...draft, terms: [...draft.terms, term], next: draft.next + 1 };
}

export function changeTerm(
  draft: TreatyDraft,
  id: number,
  changes: Partial<Record<Field, string>>,
): TreatyDraft {
  const terms = draft.terms.map((term) => (term.id === id ? { ...term, ...changes } : term));
  return { ...draft, terms };
}

/** Chooses the other nation. It cannot be the third one of an embargo too. */
export function changeNation(draft: TreatyDraft, nation: string): TreatyDraft {
  const terms = draft.terms.map((term) =>
    term.nation === nation ? { ...term, nation: "" } : term,
  );
  return { ...draft, nation, terms };
}

export function removeTerm(draft: TreatyDraft, id: number): TreatyDraft {
  return { ...draft, terms: draft.terms.filter((term) => term.id !== id) };
}

/** Starts an answer to a proposal. The view shows its terms from the player's side, so they stay as they are. */
export function counterDraft(
  nation: string,
  number: number,
  terms: readonly TreatyTerm[],
): TreatyDraft {
  const drafts = terms.flatMap((term, i) => fromTerm(term, i + 1));
  return { nation, answers: number, terms: drafts, next: terms.length + 1 };
}

const sideOf = (side: TreatySide): Direction => (side === TreatySide.SENDER ? "give" : "get");

function assetOf(
  asset: Extract<TreatyTerm["term"], { case: "payment" | "subsidy" }>["value"]["asset"],
) {
  return asset.case === "good"
    ? { good: asset.value.good, amount: toText(asset.value.amount) }
    : { good: "", amount: toText(asset.value ?? 0n) };
}

/** A term as a draft, or none if a newer server knows more kinds. */
function fromTerm({ term }: TreatyTerm, id: number): TermDraft[] {
  const make = (kind: Kind, who: Direction, fields: Partial<Record<Field, string>>) => [
    { ...BLANK, id, kind, who, ...fields },
  ];
  switch (term.case) {
    case undefined:
      return [];
    case "payment": {
      const { payer, asset, afterHours } = term.value;
      return make(term.case, sideOf(payer), { ...assetOf(asset), hours: String(afterHours) });
    }
    case "technology":
      return make(term.case, sideOf(term.value.giver), { technology: term.value.technology });
    case "subsidy": {
      const { payer, asset, everyHours, times } = term.value;
      const schedule = { every: String(everyHours), times: String(times) };
      return make(term.case, sideOf(payer), { ...assetOf(asset), ...schedule });
    }
    case "loan": {
      const { lender, amount, repayment, everyHours, instalments } = term.value;
      return make(term.case, sideOf(lender), {
        ...{ amount: toText(amount), repayment: toText(repayment) },
        ...{ every: String(everyHours), times: String(instalments) },
      });
    }
    case "embargo": {
      const { sender, other, nation, hours } = term.value;
      const who = sender && other ? "both" : sender ? "give" : "get";
      return make(term.case, who, { nation, hours: String(hours) });
    }
    case "peace":
      return make(term.case, "both", {});
    case "vassalage": {
      const { vassal, tributePercent } = term.value;
      return make(term.case, sideOf(vassal), { tribute: String(tributePercent) });
    }
    case "annexation":
      return make(term.case, sideOf(term.value.vassal), {});
    default:
      return make(term.case, "both", { hours: String(term.value.hours) });
  }
}

/** What is wrong with the fields of a term. A field that is right or not used is missing. */
export type Problems = Partial<Record<Field, string>>;

/** The term that a draft stands for, or what is wrong with it. */
export type ReadTerm =
  | { readonly term: TreatyTerm; readonly problems?: undefined }
  | { readonly term?: undefined; readonly problems: Problems };

export function readTerm(draft: TermDraft, rules: DiplomacyRules): ReadTerm {
  const problems: Problems = {};
  const amount = (field: "amount" | "repayment") => {
    const typed = parseAmount(draft[field]);
    if ("wrong" in typed) {
      problems[field] = typed.wrong;
      return 0n;
    }
    return typed.amount;
  };
  const whole = (
    field: "hours" | "every" | "times" | "tribute",
    least: number,
    most = 2 ** 32 - 1,
  ) => {
    const text = draft[field].trim();
    const value = /^\d{1,10}$/.test(text) ? Number(text) : Number.NaN;
    if (!(value >= least && value <= most)) {
      problems[field] = rules
        ? t("diplomacy.writeAWholeNumberFromTo", { least, most })
        : t("diplomacy.writeAWholeNumber");
    }
    return value;
  };
  const chosen = (field: "technology" | "nation", words: string) => {
    if (!draft[field]) {
      problems[field] = words;
    }
    return draft[field];
  };
  const lasting = () =>
    whole("hours", rules?.agreement_hours_minimum ?? 1, rules?.agreement_hours_maximum);
  const schedule = () => {
    const everyHours = whole("every", 1, rules?.schedule_interval_hours_maximum);
    const times = whole("times", 1, rules?.schedule_instalments_maximum);
    if (rules && everyHours * times > rules.schedule_hours_maximum) {
      problems.times = t("diplomacy.allOfItMustFitInto", {
        hours: describeHours(rules.schedule_hours_maximum),
      });
    }
    return { everyHours, times };
  };
  const side = draft.who === "give" ? TreatySide.SENDER : TreatySide.OTHER;
  const asset = () =>
    draft.good === ""
      ? { case: "money" as const, value: amount("amount") }
      : { case: "good" as const, value: { good: draft.good, amount: amount("amount") } };

  const term = ((): MessageInitShape<typeof TreatyTermSchema>["term"] => {
    const { kind } = draft;
    switch (kind) {
      case "payment": {
        const afterHours = whole("hours", 0, rules?.payment_hours_maximum);
        return { case: kind, value: { payer: side, asset: asset(), afterHours } };
      }
      case "technology": {
        const technology = chosen("technology", t("diplomacy.chooseATechnology2"));
        return { case: kind, value: { giver: side, technology } };
      }
      case "subsidy":
        return { case: kind, value: { payer: side, asset: asset(), ...schedule() } };
      case "loan": {
        const [lent, repayment] = [amount("amount"), amount("repayment")];
        const { everyHours, times: instalments } = schedule();
        const most = rules && (lent * BigInt(rules.loan_repayment_percent_maximum)) / 100n;
        if (lent > 0n && repayment > 0n && (repayment < lent || (most && repayment > most))) {
          problems.repayment = rules
            ? t("diplomacy.atLeastWhatIsLentAndAtMost", {
                percent: rules.loan_repayment_percent_maximum,
              })
            : t("diplomacy.atLeastWhatIsLent");
        }
        const value = { lender: side, amount: lent, repayment, everyHours, instalments };
        return { case: kind, value };
      }
      case "embargo": {
        const [sender, other] = [draft.who !== "get", draft.who !== "give"];
        const nation = chosen("nation", t("diplomacy.chooseANation2"));
        return { case: kind, value: { sender, other, nation, hours: lasting() } };
      }
      case "peace":
        return { case: kind, value: {} };
      case "vassalage": {
        const tributePercent = whole("tribute", 0, rules?.tribute_percent_maximum ?? 100);
        return { case: kind, value: { vassal: side, tributePercent } };
      }
      case "annexation":
        return { case: kind, value: { vassal: side } };
      default:
        return { case: kind, value: { hours: lasting() } };
    }
  })();
  // A number that is not one cannot be put into a message.
  return Object.keys(problems).length > 0
    ? { problems }
    : { term: create(TreatyTermSchema, { term }) };
}

/** What is set aside of the player's nation as soon as it agrees to some terms, by good, with money first. */
export function setAside(terms: readonly TreatyTerm[]): Amount[] {
  const sums = new Map<string, bigint>();
  const add = (good: string, amount: bigint) => sums.set(good, (sums.get(good) ?? 0n) + amount);
  for (const { term } of terms) {
    if (term.case === "payment" && term.value.payer === TreatySide.SENDER) {
      const { asset } = term.value;
      if (asset.case === "good") {
        add(asset.value.good, asset.value.amount);
      } else {
        add("", asset.value ?? 0n);
      }
    } else if (term.case === "loan" && term.value.lender === TreatySide.SENDER) {
      add("", term.value.amount);
    }
  }
  return [...sums]
    .map(([good, amount]) => ({ good, amount }))
    .sort((a, b) => a.good.localeCompare(b.good));
}

/** Whether the nation has less than that. */
export function isShort(needs: readonly Amount[], { finances, stock }: Economy): boolean {
  return needs.some(
    ({ good, amount }) => amount > (good === "" ? finances.money : (stock.get(good) ?? 0n)),
  );
}

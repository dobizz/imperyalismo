/** Says in plain words what standing orders want, do and risk. All words of the feature about rules are here. */
import {
  CommandResultCode,
  PreviewResultCode,
  RuleAnswer,
  type RuleEffect,
  RuleOutcome,
  type RulePreview,
  type StandingRule,
  type TreatyTermKind as TermKind,
  TreatyTermKind,
  UnitBranch,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { CommandOutcome, Intention, PreviewOutcome } from "../../net/matchStore";
import type { Names } from "../diplomacy/words";
import { formatAmount, formatMoney } from "../economy/amounts";
import { joined, listAmounts } from "../economy/catalogue";
import { describeProblem, nameWithGood } from "../economy/words";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";
import { describeStance } from "../units/words";
import type { Kind, RuleKind } from "./rules";

export type { Names };

const GAP = "…";
const either = new Intl.ListFormat("en", { type: "disjunction" });

export const KIND_NAMES: Record<Kind, string> = {
  trainWorkers: "Keep workers trained",
  buy: "Buy a good",
  sell: "Sell a good",
  build: "Build in a province",
  recruit: "Keep units in place",
  stance: "Give units a stance",
  fallBack: "Let weak units fall back",
  answerProposals: "Answer treaty proposals",
  answerCalls: "Answer calls to war",
};

/** The kinds of terms that a rule can be about, as they stand in a sentence. */
export const TERM_NAMES: readonly (readonly [TermKind, string])[] = [
  [TreatyTermKind.EMBASSY, "an embassy"],
  [TreatyTermKind.TRADE_AGREEMENT, "a trade agreement"],
  [TreatyTermKind.NON_AGGRESSION_PACT, "a non-aggression pact"],
  [TreatyTermKind.DEFENSIVE_PACT, "a defensive pact"],
  [TreatyTermKind.ALLIANCE, "an alliance"],
  [TreatyTermKind.PEACE, "peace"],
];

/** The number as text, or a gap for one that is missing. */
const number = (value: number) => (Number.isNaN(value) ? GAP : String(value).replace("-", "−"));
const amount = (value: bigint) => (value < 0n ? GAP : formatAmount(value));
const named = (key: string, name: (key: string) => string) => (key ? name(key) : GAP);

const workers = (count: number, level: WorkerLevel) =>
  `${number(count)} ${level === WorkerLevel.MASTER ? "master" : "artisan"}${count === 1 ? "" : "s"}`;
const units = (count: number) => `${number(count)} unit${count === 1 ? "" : "s"}`;

type Scope = Extract<RuleKind, { case: "stance" }>["value"]["scope"];

function unitsOf(scope: Scope, { catalogue }: Names): string {
  const chosen = scope?.units;
  if (chosen?.case === "province") {
    return `Military units in ${named(chosen.value, catalogue.province)}`;
  }
  return chosen?.value === UnitBranch.SEA ? "Warships" : "Land units";
}

function relationWords(answer: RuleAnswer, relation: number): string {
  const bound = answer === RuleAnswer.ACCEPT ? "at least" : "at most";
  return `when our relation is ${bound} ${number(relation)}`;
}

/** A rule as one sentence. What is missing in it is a gap. */
export function sentence(kind: StandingRule["kind"], names: Names): string {
  const { catalogue, nationName } = names;
  const place = (key: string) => named(key, catalogue.province);
  const who = (key: string) => (key ? nationName(key) : "anybody");
  switch (kind.case) {
    case "trainWorkers": {
      const { province, level, count } = kind.value;
      return `Keep at least ${workers(count, level)} in ${place(province)}.`;
    }
    case "buy": {
      const { good, quantity, price, stock } = kind.value;
      const goods = named(good, catalogue.good).toLowerCase();
      return `Buy up to ${amount(quantity)} ${goods} at ${amount(price)} ducats or less each, while the stock is under ${amount(stock)}.`;
    }
    case "sell": {
      const { good, quantity, price, stock } = kind.value;
      const goods = named(good, catalogue.good).toLowerCase();
      const over = stock === 0n ? "there is any" : `the stock is over ${amount(stock)}`;
      return `Sell up to ${amount(quantity)} ${goods} at ${amount(price)} ducats or more each, while ${over}.`;
    }
    case "build": {
      const { province, steps } = kind.value;
      const order = steps
        .map((step) => {
          const name = step.building ? nameWithGood(step, catalogue) : GAP;
          return `${name} until there ${step.count === 1 ? "is" : "are"} ${number(step.count)}`;
        })
        .join(", then ");
      return `Build in ${place(province)}: ${order}.`;
    }
    case "recruit": {
      const { place: where, unit, count } = kind.value;
      const at = where.case === "borders" ? "each border province" : place(where.value ?? "");
      return `Keep at least ${units(count)} of ${named(unit, catalogue.knowledge.unit)} in ${at}.`;
    }
    case "stance":
      return `${unitsOf(kind.value.scope, names)} have the stance “${describeStance(kind.value.stance)}”.`;
    case "fallBack": {
      const { scope, strengthPercent } = kind.value;
      return strengthPercent === 0
        ? `${unitsOf(scope, names)} never fall back.`
        : `${unitsOf(scope, names)} fall back when they have ${number(strengthPercent)}% of their full strength or less.`;
    }
    case "answerProposals": {
      const { nation, answer, relation, terms } = kind.value;
      const chosen = TERM_NAMES.filter(([kind]) => terms.includes(kind)).map(([, name]) => name);
      const when = relationWords(answer, relation);
      if (answer === RuleAnswer.ACCEPT) {
        return chosen.length > 0
          ? `Accept ${either.format(chosen)} from ${who(nation)}, ${when}.`
          : `Accept gifts from ${who(nation)}, ${when}.`;
      }
      const about =
        chosen.length > 0
          ? `proposals from ${who(nation)} with ${either.format(chosen)}`
          : `all proposals from ${who(nation)}`;
      return answer === RuleAnswer.REFUSE
        ? `Decline ${about}, ${when}.`
        : `Leave ${about} for me, ${when}.`;
    }
    case "answerCalls": {
      const { nation, answer, relation, attacked } = kind.value;
      const when = relationWords(answer, relation);
      const wars = attacked ? "wars in which the caller was attacked" : "any war";
      if (answer === RuleAnswer.ACCEPT) {
        return attacked
          ? `Join wars of ${who(nation)} in which the caller was attacked, ${when}.`
          : `Join all wars of ${who(nation)}, ${when}.`;
      }
      return answer === RuleAnswer.REFUSE
        ? `Refuse calls from ${who(nation)} to ${wars}, ${when}.`
        : `Leave calls from ${who(nation)} to ${wars} for me, ${when}.`;
    }
    default:
      return "A rule that this page does not know. Reload the page to see it.";
  }
}

const OUTCOMES: Partial<Record<RuleOutcome, string>> = {
  [RuleOutcome.DONE]: "it gave an order",
  [RuleOutcome.NOTHING_TO_DO]: "there is nothing to do",
  [RuleOutcome.RESERVE]: "a reserve stops it",
  [RuleOutcome.NO_STOCK]: "money or goods are missing",
  [RuleOutcome.PROVINCE_LOST]: "the province is lost",
  [RuleOutcome.OCCUPIED]: "another nation occupies the province",
  [RuleOutcome.NOT_POSSIBLE]: "it is not possible now",
  [RuleOutcome.HUNGER]: "the province is hungry",
  [RuleOutcome.INSOLVENT]: "your nation is insolvent",
  [RuleOutcome.NO_WORKERS]: "there is nobody left to train",
  [RuleOutcome.OFFER_OPEN]: "its offer is open and waits for a match",
  [RuleOutcome.OFFER_WITHDRAWN]: "the stock no longer asks for its offer",
  [RuleOutcome.OFFER_LIMIT]: "your nation has as many open offers as it can have",
  [RuleOutcome.IN_DEBT]: "your nation may not buy, because of a debt or a loan in default",
  [RuleOutcome.NO_SITE]:
    "the province has no place for what is left to build, or a technology is missing",
  [RuleOutcome.NO_UNIT]: "the unit cannot be recruited there, for want of a technology or a coast",
  [RuleOutcome.NO_REFUGE]: "there is no safe town to fall back to, so the units hold",
};

/** What came of a rule, as the end of a sentence. */
export const outcomeWords = (outcome: RuleOutcome) => OUTCOMES[outcome] ?? "it cannot act now";

/** What came of the last evaluation of a rule, and for how long that has been so. */
export function describeOutcome(
  { outcome, sinceTick }: Pick<StandingRule, "outcome" | "sinceTick">,
  minute: number,
): string {
  if (outcome === RuleOutcome.UNSPECIFIED) {
    return "It has not run yet.";
  }
  const age = minute - Math.floor(sinceTick / TICKS_PER_MINUTE);
  return `Last run: ${outcomeWords(outcome)} (${age < 1 ? "new" : `for ${formatMinutes(age)}`}).`;
}

/** The most effects of a rule that are told one by one. */
const MOST_TOLD = 5;

function describeEffect({ effect }: RuleEffect, { catalogue, nationName }: Names): string {
  switch (effect.case) {
    case "workers": {
      const { province, level, count } = effect.value;
      return `train ${workers(count, level)} in ${catalogue.province(province)}`;
    }
    case "offer": {
      const { buy, good, quantity, price } = effect.value;
      const goods = listAmounts([{ good, amount: quantity }], catalogue);
      return `offer to ${buy ? "buy" : "sell"} ${goods} at ${formatMoney(price)} each`;
    }
    case "takenBack":
      return "take its open offer back";
    case "building":
      return `order a building in ${catalogue.province(effect.value.province)}: ${nameWithGood(effect.value, catalogue)}`;
    case "units": {
      const { province, unit, count } = effect.value;
      return `recruit ${units(count)} of ${catalogue.knowledge.unit(unit)} in ${catalogue.province(province)}`;
    }
    case "stance":
      return `give ${units(effect.value.units)} the stance “${describeStance(effect.value.stance)}”`;
    case "fallBack":
      return `send ${units(effect.value.units)} to a safe town`;
    case "proposal": {
      const { nation, accepted } = effect.value;
      return `${accepted ? "accept" : "decline"} a proposal from ${nationName(nation)}`;
    }
    case "call": {
      const { caller, enemy, joined } = effect.value;
      const war = `against ${nationName(enemy)}`;
      return joined
        ? `join the war of ${nationName(caller)} ${war}`
        : `refuse the call of ${nationName(caller)} ${war}`;
    }
    default:
      return "do something that this page does not know";
  }
}

/** What a rule would do now. */
export function describePreview(
  { on, outcome, effects, costs }: Omit<RulePreview, "$typeName" | "rule" | "draft">,
  names: Names,
): string {
  if (effects.length === 0) {
    if (!on) {
      return "It is off, so it would do nothing.";
    }
    return outcome === RuleOutcome.UNSPECIFIED
      ? "That cannot be told now, because other units wait for their way first."
      : `It would do nothing: ${outcomeWords(outcome)}.`;
  }
  const told = effects.slice(0, MOST_TOLD).map((effect) => describeEffect(effect, names));
  const more = effects.length - told.length;
  const does = joined([...told, ...(more > 0 ? [`${more} more like that`] : [])]);
  const offers = effects.some(({ effect }) => effect.case === "offer");
  const price =
    costs.length > 0
      ? ` That ${offers ? "sets aside" : "costs"} ${listAmounts(costs, names.catalogue)}.`
      : "";
  const rest =
    on && outcome !== RuleOutcome.DONE && outcome !== RuleOutcome.UNSPECIFIED
      ? ` For the rest: ${outcomeWords(outcome)}.`
      : "";
  return `It would ${does}.${price}${rest}`;
}

const PACTS = [TreatyTermKind.DEFENSIVE_PACT, TreatyTermKind.ALLIANCE];

/** What a rule can lead to that the player may not expect, see "What these rules risk" in docs/design/gameplay.md. */
export function risksOf(kind: StandingRule["kind"]): string[] {
  const risks: string[] = [];
  const add = (applies: boolean, risk: string) => applies && risks.push(risk);
  if (kind.case === "recruit") {
    add(
      true,
      "It replaces units that march away. If you keep sending them to the front, it recruits new ones each time, as long as there are people and stock. Your reserves are the limit.",
    );
  }
  if (kind.case === "stance") {
    add(true, "While it is on, it overrides within a minute what you set by hand.");
  }
  if (kind.case === "fallBack" && kind.value.strengthPercent !== 0) {
    add(
      true,
      "The enemy can still strike units on their way out. A garrison leaves its town too when an enemy stands next to it, unless a rule above says otherwise.",
    );
  }
  if (kind.case === "answerProposals" && kind.value.answer === RuleAnswer.ACCEPT) {
    const { terms, nation } = kind.value;
    const pact = PACTS.some((term) => terms.includes(term));
    add(pact, "A defensive pact or an alliance brings calls to war.");
    add(
      pact || terms.includes(TreatyTermKind.NON_AGGRESSION_PACT),
      "Each pact delays a war of your own by the notice that you must give.",
    );
    add(terms.includes(TreatyTermKind.ALLIANCE), "An ally sees all that you see.");
    add(
      terms.includes(TreatyTermKind.PEACE),
      "Peace gives back all land that you occupy of the other nation, and stops a siege that is almost done.",
    );
    add(
      terms.includes(TreatyTermKind.EMBASSY),
      "An embassy shows rough figures about your nation to the other side.",
    );
    add(!nation && terms.length > 0, ANYBODY);
  }
  if (kind.case === "answerCalls") {
    const { answer, attacked, nation } = kind.value;
    const joins = answer === RuleAnswer.ACCEPT;
    add(
      joins,
      "A joined call is a war, and it can last long after you are back. The enemy may call its own partners, so one call can lead to wars with several nations.",
    );
    add(joins && !attacked, "This also takes you into every war that the caller starts itself.");
    add(joins && !nation, ANYBODY);
    add(
      answer === RuleAnswer.REFUSE,
      "To refuse a call that binds you costs relation, reputation and the pact.",
    );
  }
  return risks;
}

const ANYBODY =
  "A good relation can be made on purpose, for example with an embassy. A rule for one nation is safer than one for anybody.";

/** A warning if rules that are on accept pacts and join calls, or nothing. */
export function describeChain(kinds: readonly StandingRule["kind"][]): string {
  const pact = kinds.some(
    (kind) =>
      kind.case === "answerProposals" &&
      kind.value.answer === RuleAnswer.ACCEPT &&
      PACTS.some((term) => kind.value.terms.includes(term)),
  );
  const joins = kinds.some(
    (kind) => kind.case === "answerCalls" && kind.value.answer === RuleAnswer.ACCEPT,
  );
  return pact && joins
    ? "One rule accepts pacts and another one joins calls to war. Together they can lead your nation into a war within minutes, with nobody asked."
    : "";
}

const GONE =
  "Something in it is gone or not yours, such as the rule itself or a province that you have lost.";
const NUMBERS = "The server does not take one of its numbers. It may be too large.";
const FULL = "Your nation has as many rules as it can have.";

const REFUSALS: Partial<Record<string, Partial<Record<CommandResultCode, string>>>> = {
  putRule: {
    [CommandResultCode.NOT_ABLE]: `The rule was not saved. ${FULL}`,
    [CommandResultCode.INVALID_TARGET]: `The rule was not saved. ${GONE}`,
    [CommandResultCode.MALFORMED]: `The rule was not saved. ${NUMBERS}`,
  },
  moveRule: {
    [CommandResultCode.INVALID_TARGET]: "The rule was not moved. It is gone already.",
  },
  removeRule: {
    [CommandResultCode.INVALID_TARGET]: "The rule is gone already.",
  },
  setReserve: {
    [CommandResultCode.MALFORMED]:
      "The reserve was not changed. The server does not take the amount. It may be too large.",
  },
};

export function describeOrdersProblem(intention: Intention, outcome: CommandOutcome): string {
  const known = outcome.status === "rejected" && REFUSALS[intention.case ?? ""]?.[outcome.code];
  return known || describeProblem(intention, outcome);
}

const NO_PREVIEW: Partial<Record<PreviewResultCode, string>> = {
  [PreviewResultCode.BUSY]: "The server is busy with other previews. Try again in a moment.",
  [PreviewResultCode.NOT_ABLE]: `This cannot be saved. ${FULL}`,
  [PreviewResultCode.INVALID_TARGET]: `This cannot be saved. ${GONE}`,
  [PreviewResultCode.MALFORMED]: `This cannot be saved. ${NUMBERS}`,
};

/** Why there is no preview, or nothing if there is one. */
export function describeNoPreview(outcome: PreviewOutcome): string {
  if (typeof outcome === "string") {
    return "There is no preview, because there is no connection to the match.";
  }
  return outcome.code === PreviewResultCode.DONE
    ? ""
    : (NO_PREVIEW[outcome.code] ?? "The server could not work out a preview.");
}

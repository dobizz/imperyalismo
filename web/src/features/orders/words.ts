/** Says in plain words what standing orders want, do and risk. All words of the feature about rules are here. */

import { formatChoice, formatFacts, formatNumber, inText, t } from "../../i18n";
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

export const KIND_NAMES: Record<Kind, string> = {
  trainWorkers: t("orders.keepWorkersTrained"),
  buy: t("orders.buyAGood"),
  sell: t("orders.sellAGood"),
  build: t("orders.buildInAProvince"),
  recruit: t("orders.keepUnitsInPlace"),
  stance: t("orders.giveUnitsAStance"),
  fallBack: t("orders.letWeakUnitsFallBack"),
  answerProposals: t("orders.answerTreatyProposals"),
  answerCalls: t("orders.answerCallsToWar"),
};

/** The kinds of terms that a rule can be about, as names of their own. */
export const TERM_TITLES: readonly (readonly [TermKind, string])[] = [
  [TreatyTermKind.EMBASSY, t("diplomacy.embassy")],
  [TreatyTermKind.TRADE_AGREEMENT, t("diplomacy.tradeAgreement")],
  [TreatyTermKind.NON_AGGRESSION_PACT, t("diplomacy.nonAggressionPact")],
  [TreatyTermKind.DEFENSIVE_PACT, t("diplomacy.defensivePact")],
  [TreatyTermKind.ALLIANCE, t("diplomacy.alliance")],
  [TreatyTermKind.PEACE, t("diplomacy.peace")],
];

/** The same as they stand in a sentence. */
const TERM_NAMES: readonly (readonly [TermKind, string])[] = [
  [TreatyTermKind.EMBASSY, t("orders.anEmbassy")],
  [TreatyTermKind.TRADE_AGREEMENT, t("orders.aTradeAgreement")],
  [TreatyTermKind.NON_AGGRESSION_PACT, t("orders.aNonAggressionPact")],
  [TreatyTermKind.DEFENSIVE_PACT, t("orders.aDefensivePact")],
  [TreatyTermKind.ALLIANCE, t("orders.anAlliance")],
  [TreatyTermKind.PEACE, t("diplomacy.peaceTerm")],
];

/** One step after another: "a, then b, then c". */
const formatOrder = (steps: readonly string[]): string =>
  steps.reduceRight((rest, step) => (rest ? t("orders.thenRest", { step, rest }) : step), "");

/** The number as text, or a gap for one that is missing. */
const number = (value: number) => (Number.isNaN(value) ? GAP : formatNumber(value));
const amount = (value: bigint) => (value < 0n ? GAP : formatAmount(value));
const named = (key: string, name: (key: string) => string) => (key ? name(key) : GAP);

const workers = (count: number, level: WorkerLevel) =>
  t(level === WorkerLevel.MASTER ? "orders.countMasters" : "orders.countArtisans", {
    count,
    amount: number(count),
  });
const units = (count: number) => t("orders.countUnits", { count, amount: number(count) });

type Scope = Extract<RuleKind, { case: "stance" }>["value"]["scope"];

function unitsOf(scope: Scope, { catalogue }: Names): string {
  const chosen = scope?.units;
  if (chosen?.case === "province") {
    return t("orders.militaryUnitsIn", { value: named(chosen.value, catalogue.province) });
  }
  return chosen?.value === UnitBranch.SEA ? t("orders.warships") : t("orders.landUnits");
}

function relationWords(answer: RuleAnswer, relation: number): string {
  return t(
    answer === RuleAnswer.ACCEPT ? "orders.whenRelationAtLeast" : "orders.whenRelationAtMost",
    { relation: number(relation) },
  );
}

/** A rule as one sentence. What is missing in it is a gap. */
export function sentence(kind: StandingRule["kind"], names: Names): string {
  const { catalogue, nationName } = names;
  const place = (key: string) => named(key, catalogue.province);
  const who = (key: string) => (key ? nationName(key) : t("orders.anybodyIn"));
  switch (kind.case) {
    case "trainWorkers": {
      const { province, level, count } = kind.value;
      return t("orders.keepAtLeastIn", { count: workers(count, level), province: place(province) });
    }
    case "buy": {
      const { good, quantity, price, stock } = kind.value;
      const goods = inText(named(good, catalogue.good));
      return t("orders.buyUpToAtDucatsOr", {
        quantity: amount(quantity),
        goods,
        price: amount(price),
        stock: amount(stock),
      });
    }
    case "sell": {
      const { good, quantity, price, stock } = kind.value;
      const goods = inText(named(good, catalogue.good));
      const over =
        stock === 0n
          ? t("orders.thereIsAny")
          : t("orders.theStockIsOver", { stock: amount(stock) });
      return t("orders.sellUpToAtDucatsOr", {
        quantity: amount(quantity),
        goods,
        price: amount(price),
        over,
      });
    }
    case "build": {
      const { province, steps } = kind.value;
      const order = formatOrder(
        steps.map((step) => {
          const name = step.building ? nameWithGood(step, catalogue) : GAP;
          return t("orders.untilThere", {
            name,
            count: step.count,
            amount: number(step.count),
          });
        }),
      );
      return t("orders.buildIn", { province: place(province), order });
    }
    case "recruit": {
      const { place: where, unit, count } = kind.value;
      const at =
        where.case === "borders" ? t("orders.eachBorderProvince") : place(where.value ?? "");
      return t("orders.keepAtLeastOfIn", {
        count: units(count),
        unit: named(unit, catalogue.knowledge.unit),
        at,
      });
    }
    case "stance":
      return t("orders.haveTheStance", {
        scope: unitsOf(kind.value.scope, names),
        stance: describeStance(kind.value.stance),
      });
    case "fallBack": {
      const { scope, strengthPercent } = kind.value;
      return strengthPercent === 0
        ? t("orders.neverFallBack", { scope: unitsOf(scope, names) })
        : t("orders.fallBackWhenTheyHaveOf", {
            scope: unitsOf(scope, names),
            strengthPercent: number(strengthPercent),
          });
    }
    case "answerProposals": {
      const { nation, answer, relation, terms } = kind.value;
      const chosen = TERM_NAMES.filter(([kind]) => terms.includes(kind)).map(([, name]) => name);
      const when = relationWords(answer, relation);
      if (answer === RuleAnswer.ACCEPT) {
        return chosen.length > 0
          ? t("orders.acceptFrom", { chosen: formatChoice(chosen), nation: who(nation), when })
          : t("orders.acceptGiftsFrom", { nation: who(nation), when });
      }
      const about =
        chosen.length > 0
          ? t("orders.proposalsFromWith", { nation: who(nation), chosen: formatChoice(chosen) })
          : t("orders.allProposalsFrom", { nation: who(nation) });
      return answer === RuleAnswer.REFUSE
        ? t("orders.decline2", { about, when })
        : t("orders.leaveForMe", { about, when });
    }
    case "answerCalls": {
      const { nation, answer, relation, attacked } = kind.value;
      const when = relationWords(answer, relation);
      const wars = attacked ? t("orders.warsInWhichTheCallerWas") : t("orders.anyWar");
      if (answer === RuleAnswer.ACCEPT) {
        return attacked
          ? t("orders.joinWarsOfInWhichThe", { nation: who(nation), when })
          : t("orders.joinAllWarsOf", { nation: who(nation), when });
      }
      return answer === RuleAnswer.REFUSE
        ? t("orders.refuseCallsFromTo", { nation: who(nation), wars, when })
        : t("orders.leaveCallsFromToForMe", { nation: who(nation), wars, when });
    }
    default:
      return t("orders.aRuleThatThisPageDoes");
  }
}

const OUTCOMES: Partial<Record<RuleOutcome, string>> = {
  [RuleOutcome.DONE]: t("orders.itGaveAnOrder"),
  [RuleOutcome.NOTHING_TO_DO]: t("orders.thereIsNothingToDo"),
  [RuleOutcome.RESERVE]: t("orders.aReserveStopsIt"),
  [RuleOutcome.NO_STOCK]: t("orders.moneyOrGoodsAreMissing"),
  [RuleOutcome.PROVINCE_LOST]: t("orders.theProvinceIsLost"),
  [RuleOutcome.OCCUPIED]: t("orders.anotherNationOccupiesTheProvince"),
  [RuleOutcome.NOT_POSSIBLE]: t("orders.itIsNotPossibleNow"),
  [RuleOutcome.HUNGER]: t("orders.theProvinceIsHungry"),
  [RuleOutcome.INSOLVENT]: t("orders.yourNationIsInsolvent"),
  [RuleOutcome.NO_WORKERS]: t("orders.thereIsNobodyLeftToTrain"),
  [RuleOutcome.OFFER_OPEN]: t("orders.itsOfferIsOpenAndWaits"),
  [RuleOutcome.OFFER_WITHDRAWN]: t("orders.theStockNoLongerAsksFor"),
  [RuleOutcome.OFFER_LIMIT]: t("orders.yourNationHasAsManyOpen"),
  [RuleOutcome.IN_DEBT]: t("orders.yourNationMayNotBuyBecause"),
  [RuleOutcome.NO_SITE]: t("orders.theProvinceHasNoPlaceFor"),
  [RuleOutcome.NO_UNIT]: t("orders.theUnitCannotBeRecruitedThere"),
  [RuleOutcome.NO_REFUGE]: t("orders.thereIsNoSafeTownTo"),
};

/** What came of a rule, as the end of a sentence. */
export const outcomeWords = (outcome: RuleOutcome) =>
  OUTCOMES[outcome] ?? t("orders.itCannotActNow");

/** What came of the last evaluation of a rule, and for how long that has been so. */
export function describeOutcome(
  { outcome, sinceTick }: Pick<StandingRule, "outcome" | "sinceTick">,
  minute: number,
): string {
  if (outcome === RuleOutcome.UNSPECIFIED) {
    return t("orders.itHasNotRunYet");
  }
  const age = minute - Math.floor(sinceTick / TICKS_PER_MINUTE);
  return t("orders.lastRun", {
    outcome: outcomeWords(outcome),
    age: age < 1 ? t("orders.new") : t("orders.for", { time: formatMinutes(age) }),
  });
}

/** The most effects of a rule that are told one by one. */
const MOST_TOLD = 5;

function describeEffect({ effect }: RuleEffect, { catalogue, nationName }: Names): string {
  switch (effect.case) {
    case "workers": {
      const { province, level, count } = effect.value;
      return t("orders.trainIn", {
        count: workers(count, level),
        province: catalogue.province(province),
      });
    }
    case "offer": {
      const { buy, good, quantity, price } = effect.value;
      const goods = listAmounts([{ good, amount: quantity }], catalogue);
      return t(buy ? "orders.offerToBuy" : "orders.offerToSell", {
        goods,
        price: formatMoney(price),
      });
    }
    case "takenBack":
      return t("orders.takeItsOpenOfferBack");
    case "building":
      return t("orders.orderABuildingIn", {
        province: catalogue.province(effect.value.province),
        value: nameWithGood(effect.value, catalogue),
      });
    case "units": {
      const { province, unit, count } = effect.value;
      return t("orders.recruitOfIn", {
        count: units(count),
        unit: catalogue.knowledge.unit(unit),
        province: catalogue.province(province),
      });
    }
    case "stance":
      return t("orders.giveTheStance", {
        units: units(effect.value.units),
        stance: describeStance(effect.value.stance),
      });
    case "fallBack":
      return t("orders.sendToASafeTown", { units: units(effect.value.units) });
    case "proposal": {
      const { nation, accepted } = effect.value;
      return t(accepted ? "orders.acceptAProposal" : "orders.declineAProposal", {
        nation: nationName(nation),
      });
    }
    case "call": {
      const { caller, enemy, joined } = effect.value;
      return t(joined ? "orders.joinTheWarOf" : "orders.refuseTheCallOf", {
        caller: nationName(caller),
        enemy: nationName(enemy),
      });
    }
    default:
      return t("orders.doSomethingThatThisPageDoes");
  }
}

/** What a rule would do now. */
export function describePreview(
  { on, outcome, effects, costs }: Omit<RulePreview, "$typeName" | "rule" | "draft">,
  names: Names,
): string {
  if (effects.length === 0) {
    if (!on) {
      return t("orders.itIsOffSoItWould");
    }
    return outcome === RuleOutcome.UNSPECIFIED
      ? t("orders.thatCannotBeToldNowBecause")
      : t("orders.itWouldDoNothing", { outcome: outcomeWords(outcome) });
  }
  const told = effects.slice(0, MOST_TOLD).map((effect) => describeEffect(effect, names));
  const more = effects.length - told.length;
  const does = joined([...told, ...(more > 0 ? [t("orders.moreLikeThat", { more })] : [])]);
  const offers = effects.some(({ effect }) => effect.case === "offer");
  return formatFacts(
    [
      t("orders.itWould", { does }),
      costs.length > 0 &&
        t(offers ? "orders.thatSetsAside" : "orders.thatCosts", {
          costs: listAmounts(costs, names.catalogue),
        }),
      on &&
        outcome !== RuleOutcome.DONE &&
        outcome !== RuleOutcome.UNSPECIFIED &&
        t("orders.forTheRest", { outcome: outcomeWords(outcome) }),
    ],
    " ",
  );
}

const PACTS = [TreatyTermKind.DEFENSIVE_PACT, TreatyTermKind.ALLIANCE];

/** What a rule can lead to that the player may not expect, see "What these rules risk" in docs/design/gameplay.md. */
export function risksOf(kind: StandingRule["kind"]): string[] {
  const risks: string[] = [];
  const add = (applies: boolean, risk: string) => applies && risks.push(risk);
  if (kind.case === "recruit") {
    add(true, t("orders.itReplacesUnitsThatMarchAway"));
  }
  if (kind.case === "stance") {
    add(true, t("orders.whileItIsOnItOverrides"));
  }
  if (kind.case === "fallBack" && kind.value.strengthPercent !== 0) {
    add(true, t("orders.theEnemyCanStillStrikeUnits"));
  }
  if (kind.case === "answerProposals" && kind.value.answer === RuleAnswer.ACCEPT) {
    const { terms, nation } = kind.value;
    const pact = PACTS.some((term) => terms.includes(term));
    add(pact, t("orders.aDefensivePactOrAnAlliance"));
    add(
      pact || terms.includes(TreatyTermKind.NON_AGGRESSION_PACT),
      t("orders.eachPactDelaysAWarOf"),
    );
    add(terms.includes(TreatyTermKind.ALLIANCE), t("orders.anAllySeesAllThatYou"));
    add(terms.includes(TreatyTermKind.PEACE), t("orders.peaceGivesBackAllLandThat"));
    add(terms.includes(TreatyTermKind.EMBASSY), t("orders.anEmbassyShowsRoughFiguresAbout"));
    add(!nation && terms.length > 0, ANYBODY);
  }
  if (kind.case === "answerCalls") {
    const { answer, attacked, nation } = kind.value;
    const joins = answer === RuleAnswer.ACCEPT;
    add(joins, t("orders.aJoinedCallIsAWar"));
    add(joins && !attacked, t("orders.thisAlsoTakesYouIntoEvery"));
    add(joins && !nation, ANYBODY);
    add(answer === RuleAnswer.REFUSE, t("orders.toRefuseACallThatBinds"));
  }
  return risks;
}

const ANYBODY = t("orders.aGoodRelationCanBeMade");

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
  return pact && joins ? t("orders.oneRuleAcceptsPactsAndAnother") : "";
}

const GONE = t("orders.somethingInItIsGoneOr");
const NUMBERS = t("orders.theServerDoesNotTakeOne");
const FULL = t("orders.yourNationHasAsManyRules");

const REFUSALS: Partial<Record<string, Partial<Record<CommandResultCode, string>>>> = {
  putRule: {
    [CommandResultCode.NOT_ABLE]: formatFacts([t("orders.theRuleWasNotSaved"), FULL], " "),
    [CommandResultCode.INVALID_TARGET]: formatFacts([t("orders.theRuleWasNotSaved2"), GONE], " "),
    [CommandResultCode.MALFORMED]: formatFacts([t("orders.theRuleWasNotSaved3"), NUMBERS], " "),
  },
  moveRule: {
    [CommandResultCode.INVALID_TARGET]: t("orders.theRuleWasNotMovedIt"),
  },
  removeRule: {
    [CommandResultCode.INVALID_TARGET]: t("orders.theRuleIsGoneAlready"),
  },
  setReserve: {
    [CommandResultCode.MALFORMED]: t("orders.theReserveWasNotChangedThe"),
  },
};

export function describeOrdersProblem(intention: Intention, outcome: CommandOutcome): string {
  const known = outcome.status === "rejected" && REFUSALS[intention.case ?? ""]?.[outcome.code];
  return known || describeProblem(intention, outcome);
}

const NO_PREVIEW: Partial<Record<PreviewResultCode, string>> = {
  [PreviewResultCode.BUSY]: t("orders.theServerIsBusyWithOther"),
  [PreviewResultCode.NOT_ABLE]: formatFacts([t("orders.thisCannotBeSaved"), FULL], " "),
  [PreviewResultCode.INVALID_TARGET]: formatFacts([t("orders.thisCannotBeSaved2"), GONE], " "),
  [PreviewResultCode.MALFORMED]: formatFacts([t("orders.thisCannotBeSaved3"), NUMBERS], " "),
};

/** Why there is no preview, or nothing if there is one. */
export function describeNoPreview(outcome: PreviewOutcome): string {
  if (typeof outcome === "string") {
    return t("orders.thereIsNoPreviewBecauseThere");
  }
  return outcome.code === PreviewResultCode.DONE
    ? ""
    : (NO_PREVIEW[outcome.code] ?? t("orders.theServerCouldNotWorkOut"));
}

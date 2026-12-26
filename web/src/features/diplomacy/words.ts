/** Says in plain words how nations stand and what treaties mean. */
import { type Resolution, ResolutionKind } from "../../net/gen/imperyalismo/v1/congress_pb";
import {
  CommandResultCode,
  type Contract,
  DiplomaticCause,
  PactKind,
} from "../../net/gen/imperyalismo/v1/server_pb";
import {
  type GoodAmount,
  TreatySide,
  type TreatyTerm,
} from "../../net/gen/imperyalismo/v1/treaty_pb";
import type { CommandOutcome, Intention } from "../../net/matchStore";
import { formatMoney } from "../economy/amounts";
import { type Catalogue, listAmounts } from "../economy/catalogue";
import { describeProblem } from "../economy/words";
import type { DiplomacyRules } from "./catalogue";

/** The names that a description needs. */
export interface Names {
  readonly catalogue: Catalogue;
  readonly nationName: (key: string) => string;
}

export const signed = (points: number) =>
  points > 0 ? `+${points}` : points < 0 ? `−${-points}` : "0";

/** A relation as a word, by how far it is on the way to its limit. Empty without the limits. */
export function relationWord(relation: number, rules: DiplomacyRules): string {
  if (!rules) {
    return "";
  }
  const share = relation / (relation < 0 ? -rules.relation_minimum : rules.relation_maximum);
  if (share >= 0.5) {
    return "Close";
  }
  if (share >= 0.1) {
    return "Friendly";
  }
  if (share > -0.1) {
    return "Neutral";
  }
  return share > -0.5 ? "Strained" : "Hostile";
}

/** A reputation as a word, compared with what every nation starts with. Empty without the limits. */
export function reputationWord(reputation: number, rules: DiplomacyRules): string {
  if (!rules) {
    return "";
  }
  if (reputation > rules.reputation_start) {
    return "Trusted";
  }
  const share = reputation / rules.reputation_start;
  return share >= 0.75 ? "Ordinary" : share >= 0.4 ? "Doubtful" : "Notorious";
}

/** The word, if there is one, with the number. */
export const withNumber = (word: string, number: string) => (word ? `${word} (${number})` : number);

const CAUSES: Partial<Record<DiplomaticCause, string>> = {
  [DiplomaticCause.TRADE_AGREEMENT]: "Trade agreement",
  [DiplomaticCause.TRADE_COMPLETED]: "Trade",
  [DiplomaticCause.EMBASSY_OPENED]: "Embassy opened",
  [DiplomaticCause.NON_AGGRESSION_PACT]: "Non-aggression pact",
  [DiplomaticCause.DEFENSIVE_PACT]: "Defensive pact",
  [DiplomaticCause.ALLIANCE]: "Alliance",
  [DiplomaticCause.ROYAL_MARRIAGE]: "Royal marriage",
  [DiplomaticCause.GIFT]: "Gift",
  [DiplomaticCause.TREATY_KEPT]: "Treaty kept",
  [DiplomaticCause.CALL_HONOURED]: "Call to arms honoured",
  [DiplomaticCause.PEACE_SIGNED]: "Peace signed",
  [DiplomaticCause.EMBARGO]: "Embargo",
  [DiplomaticCause.LOAN_DEFAULT]: "Loan in default",
  [DiplomaticCause.SPY_CAUGHT]: "Spy caught",
  [DiplomaticCause.CALL_REFUSED]: "Call to arms refused",
  [DiplomaticCause.TREATY_BROKEN]: "Treaty broken",
  [DiplomaticCause.WAR_DECLARED]: "War declared",
  [DiplomaticCause.WAR_WITHOUT_CAUSE]: "War without a cause",
  [DiplomaticCause.MINOR_CONQUERED]: "Minor nation conquered",
  [DiplomaticCause.CONDEMNED]: "Condemned by the Congress",
};

export const describeCause = (cause: DiplomaticCause) => CAUSES[cause] ?? "Something else";

const PACTS: Partial<Record<PactKind, string>> = {
  [PactKind.NON_AGGRESSION]: "Non-aggression pact",
  [PactKind.DEFENSIVE]: "Defensive pact",
  [PactKind.ALLIANCE]: "Alliance",
};

/** The name of a pact, or empty for none. */
export const pactName = (kind: PactKind) => PACTS[kind] ?? "";

/** Whole hours: "1 hour", "36 hours" or "3 days". */
export function describeHours(hours: number): string {
  if (hours >= 48 && hours % 24 === 0) {
    return `${hours / 24} days`;
  }
  return hours === 1 ? "1 hour" : `${hours} hours`;
}

/** Who gives something in a term, as the player's nation sees it. */
export type Direction = "give" | "get" | "both";

export interface Said {
  readonly direction: Direction;
  readonly words: string;
}

const from = (side: TreatySide): Direction => (side === TreatySide.SENDER ? "give" : "get");

function assetWords(
  asset:
    | { case: "money"; value: bigint }
    | { case: "good"; value: GoodAmount }
    | { case: undefined; value?: undefined },
  catalogue: Catalogue,
): string {
  switch (asset.case) {
    case "money":
      return formatMoney(asset.value);
    case "good":
      return listAmounts([asset.value], catalogue);
    default:
      return "something";
  }
}

/** One term in the words of the column that it stands in: "You give", "You get" or "Both of you". */
export function describeTerm({ term }: TreatyTerm, { catalogue, nationName }: Names): Said {
  const lasting = (words: string, hours: number): Said => ({
    direction: "both",
    words: `${words} for ${describeHours(hours)}`,
  });
  switch (term.case) {
    case "payment": {
      const { payer, asset, afterHours } = term.value;
      const when = afterHours === 0 ? "at once" : `after ${describeHours(afterHours)}`;
      return { direction: from(payer), words: `${assetWords(asset, catalogue)} ${when}` };
    }
    case "technology": {
      const { giver, technology } = term.value;
      const name = catalogue.knowledge.tech(technology);
      return { direction: from(giver), words: `the technology ${name}` };
    }
    case "subsidy": {
      const { payer, asset, everyHours, times } = term.value;
      const words = `${assetWords(asset, catalogue)} every ${describeHours(everyHours)}, ${times} times`;
      return { direction: from(payer), words };
    }
    case "loan": {
      const { lender, amount, repayment, everyHours, instalments } = term.value;
      const back = `${formatMoney(repayment)} in ${instalments} instalments, one every ${describeHours(everyHours)}`;
      const words = `a loan of ${formatMoney(amount)}, paid back as ${back}`;
      return { direction: from(lender), words };
    }
    case "embargo": {
      const { sender, other, nation, hours } = term.value;
      const words = `no trade with ${nationName(nation)} for ${describeHours(hours)}`;
      return { direction: sender && other ? "both" : sender ? "give" : "get", words };
    }
    case "embassy":
      return lasting("embassies", term.value.hours);
    case "tradeAgreement":
      return lasting("a trade agreement with low tariffs", term.value.hours);
    case "peace":
      return { direction: "both", words: "peace" };
    case "nonAggressionPact":
      return lasting("a non-aggression pact", term.value.hours);
    case "defensivePact":
      return lasting("a defensive pact", term.value.hours);
    case "alliance":
      return lasting("an alliance", term.value.hours);
    case "vassalage": {
      const { vassal, tributePercent } = term.value;
      const tribute = `${tributePercent}% of ${vassal === TreatySide.SENDER ? "your" : "their"} taxes every hour`;
      const words =
        vassal === TreatySide.SENDER
          ? `your allegiance: you become their vassal and pay them ${tribute}. They are called to protect you when somebody declares war on you`
          : `their allegiance: they become your vassal and pay you ${tribute}. You are called to protect them when somebody declares war on them`;
      return { direction: from(vassal), words };
    }
    case "annexation": {
      const whose = term.value.vassal === TreatySide.SENDER ? "your" : "their";
      const words = `${whose} whole nation: all ${whose} provinces, goods, money, debts and units. It ends`;
      return { direction: from(term.value.vassal), words };
    }
    default:
      return { direction: "both", words: "something that this version of the game does not know" };
  }
}

/** What a resolution of a Congress asks for: "an embargo on Mali". */
export function describeResolution(
  { kind, proposer, nation, province }: Resolution,
  { catalogue, nationName }: Names,
  own: string,
): string {
  const whom = nation === own ? "you" : nationName(nation);
  switch (kind) {
    case ResolutionKind.EMBARGO:
      return `an embargo on ${whom}`;
    case ResolutionKind.CLAIM: {
      const whose = proposer === own ? "your claim" : `the claim of ${nationName(proposer)}`;
      return `${whose} to ${catalogue.province(province)}, against ${whom}`;
    }
    case ResolutionKind.CONDEMNATION:
      return `a condemnation of ${whom}`;
    default:
      return "something that this version of the game does not know";
  }
}

/** How a subsidy or a loan in force stands. `wait` is the time to its next instalment, in words. */
export function describeContract(contract: Contract, wait: string, catalogue: Catalogue): string {
  const { good, left, instalments, lateSinceTick, defaulted, debtorInsolvent } = contract;
  const rest = `${listAmounts([{ good, amount: left }], catalogue)} left`;
  const state = defaulted
    ? "in default, all of it is due"
    : lateSinceTick
      ? "late"
      : `in ${instalments} ${instalments === 1 ? "instalment" : "instalments"}, the next ${wait}`;
  return `${rest}, ${state}${debtorInsolvent ? ". The borrower is insolvent" : ""}`;
}

const { INVALID_TARGET, NOT_ABLE, MALFORMED } = CommandResultCode;

const GONE = "The proposal is gone. It was answered, withdrawn or has lapsed.";
/** The server says only that it is not possible, so these name what the reason may be. */
const LACKING =
  "Your nation may lack the goods, the money or a technology, be in default on a loan or bankrupt, or owe too many loans. A technology may be too new, or one that you know. The two of you may have such an agreement already, lack the embassy that a term needs, or need peace first. A vassal signs no defensive pact, alliance or other vassalage, and an overlord cannot become a vassal.";
const ANNEXING =
  "An annexation needs a long vassalage, and a vassal that has no war, no occupied province and no loan from others.";
const NOT_MADE: Partial<Record<CommandResultCode, string>> = {
  [NOT_ABLE]: `The proposal was not made. ${LACKING} ${ANNEXING} You may also have too many open proposals.`,
  [MALFORMED]: "The proposal was not made. The server does not take these terms together.",
};

const REFUSALS: Partial<Record<string, Partial<Record<CommandResultCode, string>>>> = {
  proposeTreaty: {
    ...NOT_MADE,
    [INVALID_TARGET]: "The proposal was not made. A nation in it is not in this match.",
  },
  counterTreaty: { ...NOT_MADE, [INVALID_TARGET]: GONE },
  acceptTreaty: {
    [INVALID_TARGET]: GONE,
    [NOT_ABLE]: `The treaty was not signed. ${LACKING} ${ANNEXING} You may also have too many treaties with each other.`,
  },
  closeTreatyProposal: { [INVALID_TARGET]: GONE },
  breakTreaty: {
    [INVALID_TARGET]: "Nothing was broken. The treaty has ended, or only a debt is left of it.",
  },
  releaseVassal: {
    [INVALID_TARGET]: "Nobody was released. That nation is no longer your vassal.",
  },
  declareWar: {
    [NOT_ABLE]:
      "War was not declared. You are at war already, a truce holds, you have given notice before, or your nation is bankrupt. A vassal can declare war only on its overlord, and nobody on an annexed nation.",
    [INVALID_TARGET]: "War was not declared. That nation is not in this match.",
  },
  subsidizeMinorNation: {
    [NOT_ABLE]:
      "The subsidy was not changed. You are at war with them, they are no more, or your nation is bankrupt.",
    [MALFORMED]: "The subsidy was not changed. It is more than a nation can pay.",
    [INVALID_TARGET]: "The subsidy was not changed. That nation is not in this match.",
  },
  openConference: {
    [NOT_ABLE]:
      "The conference was not opened. The war may be too young, you may not be far enough ahead, one may be open or refused a short while ago, or your nation is bankrupt.",
  },
  setDemands: {
    [NOT_ABLE]:
      "The demands were not made. They cost more points than you have, you are not ahead in this war, or your nation is bankrupt.",
    [INVALID_TARGET]:
      "The demands were not made. The conference has ended, or a province is no longer theirs as far as you know.",
  },
  answerConference: {
    [NOT_ABLE]:
      "Nothing was signed. You do not have the money, are in default on a loan, or your nation is bankrupt.",
    [INVALID_TARGET]:
      "Nothing was answered. The demands have just changed, or the conference has ended.",
  },
  proposeResolution: {
    [NOT_ABLE]:
      "Nothing was proposed. The Congress votes now, or none follows before the match ends.",
    [INVALID_TARGET]:
      "Nothing was proposed. That nation has lost the game, or you have no claim to that province any more as far as you know.",
  },
  withdrawResolution: { [NOT_ABLE]: "Nothing was withdrawn. The vote has begun." },
  castVote: { [NOT_ABLE]: "Your vote did not count. That vote is over." },
  answerCall: {
    [INVALID_TARGET]: "The call is gone. You have answered it, or it has lapsed.",
    [NOT_ABLE]: "You cannot join that war now.",
  },
};

export function describeDiplomacyProblem(intention: Intention, outcome: CommandOutcome): string {
  const known = outcome.status === "rejected" && REFUSALS[intention.case ?? ""]?.[outcome.code];
  return known || describeProblem(intention, outcome);
}

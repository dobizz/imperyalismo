/** Says in plain words how nations stand and what treaties mean. */

import { formatSigned, t } from "../../i18n";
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

export const signed = formatSigned;

/** A relation as a word, by how far it is on the way to its limit. Empty without the limits. */
export function relationWord(relation: number, rules: DiplomacyRules): string {
  if (!rules) {
    return "";
  }
  const share = relation / (relation < 0 ? -rules.relation_minimum : rules.relation_maximum);
  if (share >= 0.5) {
    return t("diplomacy.close");
  }
  if (share >= 0.1) {
    return t("diplomacy.friendly");
  }
  if (share > -0.1) {
    return t("diplomacy.neutral");
  }
  return share > -0.5 ? t("diplomacy.strained") : t("diplomacy.hostile");
}

/** A reputation as a word, compared with what every nation starts with. Empty without the limits. */
export function reputationWord(reputation: number, rules: DiplomacyRules): string {
  if (!rules) {
    return "";
  }
  if (reputation > rules.reputation_start) {
    return t("diplomacy.trusted");
  }
  const share = reputation / rules.reputation_start;
  return share >= 0.75
    ? t("diplomacy.ordinary")
    : share >= 0.4
      ? t("diplomacy.doubtful")
      : t("diplomacy.notorious");
}

/** The word, if there is one, with the number. */
export const withNumber = (word: string, number: string) =>
  word ? t("diplomacy.relationIs", { word, number }) : number;

const CAUSES: Partial<Record<DiplomaticCause, string>> = {
  [DiplomaticCause.TRADE_AGREEMENT]: t("diplomacy.tradeAgreement"),
  [DiplomaticCause.TRADE_COMPLETED]: t("diplomacy.trade"),
  [DiplomaticCause.EMBASSY_OPENED]: t("diplomacy.embassyOpened"),
  [DiplomaticCause.NON_AGGRESSION_PACT]: t("diplomacy.nonAggressionPact"),
  [DiplomaticCause.DEFENSIVE_PACT]: t("diplomacy.defensivePact"),
  [DiplomaticCause.ALLIANCE]: t("diplomacy.alliance"),
  [DiplomaticCause.ROYAL_MARRIAGE]: t("diplomacy.royalMarriage"),
  [DiplomaticCause.GIFT]: t("diplomacy.gift"),
  [DiplomaticCause.TREATY_KEPT]: t("diplomacy.treatyKept"),
  [DiplomaticCause.CALL_HONOURED]: t("diplomacy.callToArmsHonoured"),
  [DiplomaticCause.PEACE_SIGNED]: t("diplomacy.peaceSigned"),
  [DiplomaticCause.EMBARGO]: t("diplomacy.embargo"),
  [DiplomaticCause.LOAN_DEFAULT]: t("diplomacy.loanInDefault"),
  [DiplomaticCause.SPY_CAUGHT]: t("diplomacy.spyCaught"),
  [DiplomaticCause.CALL_REFUSED]: t("diplomacy.callToArmsRefused"),
  [DiplomaticCause.TREATY_BROKEN]: t("diplomacy.treatyBroken"),
  [DiplomaticCause.WAR_DECLARED]: t("diplomacy.warDeclared"),
  [DiplomaticCause.WAR_WITHOUT_CAUSE]: t("diplomacy.warWithoutACause"),
  [DiplomaticCause.MINOR_CONQUERED]: t("diplomacy.minorNationConquered"),
  [DiplomaticCause.CONDEMNED]: t("diplomacy.condemnedByTheCongress"),
};

export const describeCause = (cause: DiplomaticCause) =>
  CAUSES[cause] ?? t("diplomacy.somethingElse");

const PACTS: Partial<Record<PactKind, string>> = {
  [PactKind.NON_AGGRESSION]: t("diplomacy.nonAggressionPact"),
  [PactKind.DEFENSIVE]: t("diplomacy.defensivePact"),
  [PactKind.ALLIANCE]: t("diplomacy.alliance"),
};

/** The name of a pact, or empty for none. */
export const pactName = (kind: PactKind) => PACTS[kind] ?? "";

/** Whole hours: "1 hour", "36 hours" or "3 days". */
export function describeHours(hours: number): string {
  if (hours >= 48 && hours % 24 === 0) {
    return t("diplomacy.days", { count: hours / 24 });
  }
  return t("diplomacy.hours", { count: hours });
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
      return t("diplomacy.something");
  }
}

/** One term in the words of the column that it stands in: "You give", "You get" or "Both of you". */
export function describeTerm({ term }: TreatyTerm, { catalogue, nationName }: Names): Said {
  const both = (words: string): Said => ({ direction: "both", words });
  switch (term.case) {
    case "payment": {
      const { payer, asset, afterHours } = term.value;
      const what = assetWords(asset, catalogue);
      const words =
        afterHours === 0
          ? t("diplomacy.atOnce", { asset: what })
          : t("diplomacy.afterAsset", { asset: what, time: describeHours(afterHours) });
      return { direction: from(payer), words };
    }
    case "technology": {
      const { giver, technology } = term.value;
      const name = catalogue.knowledge.tech(technology);
      return { direction: from(giver), words: t("diplomacy.theTechnology", { name }) };
    }
    case "subsidy": {
      const { payer, asset, everyHours, times } = term.value;
      const words = t("diplomacy.everyTimes", {
        asset: assetWords(asset, catalogue),
        interval: describeHours(everyHours),
        times,
      });
      return { direction: from(payer), words };
    }
    case "loan": {
      const { lender, amount, repayment, everyHours, instalments } = term.value;
      const words = t("diplomacy.inInstalmentsOneEvery", {
        amount: formatMoney(amount),
        repayment: formatMoney(repayment),
        instalments,
        interval: describeHours(everyHours),
      });
      return { direction: from(lender), words };
    }
    case "embargo": {
      const { sender, other, nation, hours } = term.value;
      const words = t("diplomacy.noTradeWithFor", {
        nation: nationName(nation),
        hours: describeHours(hours),
      });
      return { direction: sender && other ? "both" : sender ? "give" : "get", words };
    }
    case "embassy":
      return both(t("diplomacy.embassiesFor", { hours: describeHours(term.value.hours) }));
    case "tradeAgreement":
      return both(t("diplomacy.tradeAgreementFor", { hours: describeHours(term.value.hours) }));
    case "peace":
      return both(t("diplomacy.peaceTerm"));
    case "nonAggressionPact":
      return both(t("diplomacy.nonAggressionFor", { hours: describeHours(term.value.hours) }));
    case "defensivePact":
      return both(t("diplomacy.defensiveFor", { hours: describeHours(term.value.hours) }));
    case "alliance":
      return both(t("diplomacy.allianceFor", { hours: describeHours(term.value.hours) }));
    case "vassalage": {
      const { vassal, tributePercent } = term.value;
      const words =
        vassal === TreatySide.SENDER
          ? t("diplomacy.yourAllegianceYouBecomeTheirVassal", { percent: tributePercent })
          : t("diplomacy.theirAllegianceTheyBecomeYourVassal", { percent: tributePercent });
      return { direction: from(vassal), words };
    }
    case "annexation": {
      const ours = term.value.vassal === TreatySide.SENDER;
      const words = t(ours ? "diplomacy.yourWholeNation" : "diplomacy.theirWholeNation");
      return { direction: from(term.value.vassal), words };
    }
    default:
      return both(t("diplomacy.somethingThatThisVersionOfThe"));
  }
}

/** What a resolution of a Congress asks for: "an embargo on Mali". */
export function describeResolution(
  { kind, proposer, nation, province }: Resolution,
  { catalogue, nationName }: Names,
  own: string,
): string {
  const onUs = nation === own;
  const name = nationName(nation);
  switch (kind) {
    case ResolutionKind.EMBARGO:
      return onUs ? t("diplomacy.anEmbargoOnYou") : t("diplomacy.anEmbargoOn", { nation: name });
    case ResolutionKind.CLAIM: {
      const place = catalogue.province(province);
      if (proposer === own) {
        return t("diplomacy.yourClaim", { province: place, nation: name });
      }
      const claimant = nationName(proposer);
      return onUs
        ? t("diplomacy.claimOnYou", { proposer: claimant, province: place })
        : t("diplomacy.theClaimOf", { proposer: claimant, province: place, nation: name });
    }
    case ResolutionKind.CONDEMNATION:
      return onUs
        ? t("diplomacy.aCondemnationOfYou")
        : t("diplomacy.aCondemnationOf", { nation: name });
    default:
      return t("diplomacy.somethingThatThisVersionOfThe");
  }
}

/** How a subsidy or a loan in force stands. `time` is the time to its next instalment. */
export function describeContract(contract: Contract, time: string, catalogue: Catalogue): string {
  const { good, left, instalments, lateSinceTick, defaulted, debtorInsolvent } = contract;
  const rest = listAmounts([{ good, amount: left }], catalogue);
  const state = defaulted
    ? t("diplomacy.inDefaultAllOfItIs")
    : lateSinceTick
      ? t("diplomacy.late")
      : t("diplomacy.inTheNext", { instalments, time });
  return t(debtorInsolvent ? "diplomacy.leftInsolvent" : "diplomacy.left", { rest, state });
}

const { INVALID_TARGET, NOT_ABLE, MALFORMED } = CommandResultCode;

const GONE = t("diplomacy.theProposalIsGoneItWas");
/** The server says only that it is not possible, so these name what the reason may be. */
const LACKING = t("diplomacy.yourNationMayLackTheGoods");
const ANNEXING = t("diplomacy.anAnnexationNeedsALongVassalage");
const NOT_MADE: Partial<Record<CommandResultCode, string>> = {
  [NOT_ABLE]: t("diplomacy.theProposalWasNotMadeYou", { lacking: LACKING, annexing: ANNEXING }),
  [MALFORMED]: t("diplomacy.theProposalWasNotMadeThe"),
};

const REFUSALS: Partial<Record<string, Partial<Record<CommandResultCode, string>>>> = {
  proposeTreaty: {
    ...NOT_MADE,
    [INVALID_TARGET]: t("diplomacy.theProposalWasNotMadeA"),
  },
  counterTreaty: { ...NOT_MADE, [INVALID_TARGET]: GONE },
  acceptTreaty: {
    [INVALID_TARGET]: GONE,
    [NOT_ABLE]: t("diplomacy.theTreatyWasNotSignedYou", { lacking: LACKING, annexing: ANNEXING }),
  },
  closeTreatyProposal: { [INVALID_TARGET]: GONE },
  breakTreaty: {
    [INVALID_TARGET]: t("diplomacy.nothingWasBrokenTheTreatyHas"),
  },
  releaseVassal: {
    [INVALID_TARGET]: t("diplomacy.nobodyWasReleasedThatNationIs"),
  },
  declareWar: {
    [NOT_ABLE]: t("diplomacy.warWasNotDeclaredYouAre"),
    [INVALID_TARGET]: t("diplomacy.warWasNotDeclaredThatNation"),
  },
  subsidizeMinorNation: {
    [NOT_ABLE]: t("diplomacy.theSubsidyWasNotChangedYou"),
    [MALFORMED]: t("diplomacy.theSubsidyWasNotChangedIt"),
    [INVALID_TARGET]: t("diplomacy.theSubsidyWasNotChangedThat"),
  },
  openConference: {
    [NOT_ABLE]: t("diplomacy.theConferenceWasNotOpenedThe"),
  },
  setDemands: {
    [NOT_ABLE]: t("diplomacy.theDemandsWereNotMadeThey"),
    [INVALID_TARGET]: t("diplomacy.theDemandsWereNotMadeThe"),
  },
  answerConference: {
    [NOT_ABLE]: t("diplomacy.nothingWasSignedYouDoNot"),
    [INVALID_TARGET]: t("diplomacy.nothingWasAnsweredTheDemandsHave"),
  },
  proposeResolution: {
    [NOT_ABLE]: t("diplomacy.nothingWasProposedTheCongressVotes"),
    [INVALID_TARGET]: t("diplomacy.nothingWasProposedThatNationHas"),
  },
  withdrawResolution: { [NOT_ABLE]: t("diplomacy.nothingWasWithdrawnTheVoteHas") },
  castVote: { [NOT_ABLE]: t("diplomacy.yourVoteDidNotCountThat") },
  answerCall: {
    [INVALID_TARGET]: t("diplomacy.theCallIsGoneYouHave"),
    [NOT_ABLE]: t("diplomacy.youCannotJoinThatWarNow"),
  },
};

export function describeDiplomacyProblem(intention: Intention, outcome: CommandOutcome): string {
  const known = outcome.status === "rejected" && REFUSALS[intention.case ?? ""]?.[outcome.code];
  return known || describeProblem(intention, outcome);
}

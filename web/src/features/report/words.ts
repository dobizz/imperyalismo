/** Says in plain words what happened while the player was away. All words of the report are here. */

import { formatFacts, inText, type MessageKey, t } from "../../i18n";
import { ResolutionKind } from "../../net/gen/imperyalismo/v1/congress_pb";
import {
  type AwayCount,
  AwayEvent,
  AwayImportance,
  type AwayLine,
  AwayReason,
  type AwayReport,
  AwayRuleKind,
  type AwaySubject,
  SpyMission,
  SpyOutcome,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Names } from "../diplomacy/words";
import { formatMoney } from "../economy/amounts";
import { joined, listAmounts } from "../economy/catalogue";
import { KIND_NAMES, outcomeWords } from "../orders/words";
import { formatMinutes, formatTicks, TICKS_PER_MINUTE } from "../technology/time";

export const TITLE = t("report.whileYouWereAway");
export const CONTINUE = t("report.continue");

const MINUTES_PER_DAY = 24 * 60;

/** A length of time in the largest units that matter: "3 days 4 h". */
function duration(ticks: number): string {
  const minutes = Math.floor(ticks / TICKS_PER_MINUTE);
  if (minutes < 1) {
    return t("report.aMoment");
  }
  const days = Math.floor(minutes / MINUTES_PER_DAY);
  if (days === 0) {
    return formatTicks(minutes * TICKS_PER_MINUTE);
  }
  const hours = Math.floor((minutes % MINUTES_PER_DAY) / 60);
  return formatFacts([t("lobby.days", { days }), hours > 0 && formatMinutes(hours * 60)], " ");
}

/** Who looked after the nation meanwhile, if somebody did. */
const describeCaretaker = ({ caretakerSinceTick, toTick }: AwayReport) =>
  caretakerSinceTick > 0
    ? t("report.aCaretakerLookedAfterYourNation", { time: duration(toTick - caretakerSinceTick) })
    : "";

export function describeAbsence(report: AwayReport): string {
  const { lastVisitTick, fromTick, toTick } = report;
  return formatFacts(
    [
      t("report.theMatchWentOnFor", { time: duration(toTick - lastVisitTick) }),
      describeCaretaker(report),
      fromTick > lastVisitTick &&
        t("report.thisIsAboutTheLast", { time: duration(toTick - fromTick) }),
    ],
    " ",
  );
}

/** For a report without a line. */
export const describeQuiet = (report: AwayReport) =>
  formatFacts(
    [
      t("report.nothingHappenedWhileYouWereAway", {
        time: duration(report.toTick - report.lastVisitTick),
      }),
      describeCaretaker(report),
    ],
    " ",
  );

/** The importance as a mark that needs no colour, and as a word. */
export const IMPORTANCE: Readonly<Record<AwayImportance, readonly [mark: string, word: string]>> = {
  [AwayImportance.UNSPECIFIED]: ["·", t("report.minor")],
  [AwayImportance.MINOR]: ["·", t("report.minor")],
  [AwayImportance.NORMAL]: ["•", t("report.news")],
  [AwayImportance.IMPORTANT]: ["!", t("report.important")],
  [AwayImportance.CRITICAL]: ["!!", t("report.critical")],
};

/** When it happened last. */
export function describeAge({ lastTick, going }: AwayLine, { toTick }: AwayReport): string {
  return going ? t("report.now") : t("report.ago", { time: duration(toTick - lastTick) });
}

const RULES: Readonly<Record<AwayRuleKind, string>> = {
  [AwayRuleKind.UNSPECIFIED]: "",
  [AwayRuleKind.TRAIN_WORKERS]: KIND_NAMES.trainWorkers,
  [AwayRuleKind.BUY]: KIND_NAMES.buy,
  [AwayRuleKind.SELL]: KIND_NAMES.sell,
  [AwayRuleKind.BUILD]: KIND_NAMES.build,
  [AwayRuleKind.RECRUIT]: KIND_NAMES.recruit,
  [AwayRuleKind.STANCE]: KIND_NAMES.stance,
  [AwayRuleKind.FALL_BACK]: KIND_NAMES.fallBack,
  [AwayRuleKind.ANSWER_PROPOSALS]: KIND_NAMES.answerProposals,
  [AwayRuleKind.ANSWER_CALLS]: KIND_NAMES.answerCalls,
};

const MISSIONS: Readonly<Record<SpyMission, string>> = {
  [SpyMission.UNSPECIFIED]: t("report.aMission"),
  [SpyMission.SCOUT]: t("espionage.scoutingKind"),
  [SpyMission.STEAL_TECHNOLOGY]: t("report.stealingATechnology"),
  [SpyMission.SABOTAGE]: t("espionage.sabotage"),
  [SpyMission.COUNTER_SPY]: t("report.counterSpying"),
};

const MISSION_ENDS = {
  [SpyOutcome.UNSPECIFIED]: undefined,
  [SpyOutcome.SUCCESS]: "report.spiesSucceeded",
  [SpyOutcome.FOUND_NOTHING]: "report.spiesFoundNothing",
  [SpyOutcome.FAILURE]: "report.spiesFailed",
  [SpyOutcome.CAUGHT]: "report.spiesFailed",
} as const satisfies Record<SpyOutcome, MessageKey | undefined>;

const CONFERENCE_ENDS: Partial<
  Record<
    AwayReason,
    | "report.conferenceWithPeace"
    | "report.conferenceWithPeaceForOthers"
    | "report.conferenceRefused"
  >
> = {
  [AwayReason.PEACE]: "report.conferenceWithPeace",
  [AwayReason.PEACE_WITHOUT_US]: "report.conferenceWithPeaceForOthers",
  [AwayReason.REFUSED]: "report.conferenceRefused",
};

const CONGRESS_ENDS: Partial<Record<AwayReason, "report.voteAdopted" | "report.voteRejected">> = {
  [AwayReason.ADOPTED]: "report.voteAdopted",
  [AwayReason.REJECTED]: "report.voteRejected",
};

/** One line of the report as a sentence. */
export function describeLine(line: AwayLine, { catalogue, nationName }: Names): string {
  const { times, going, rule, reason, subjects, subjectCount } = line;
  const nation = (key: string) => (key ? nationName(key) : t("report.anUnknownNation"));
  const province = (key: string) =>
    key ? catalogue.province(key) : t("report.aPlaceWithoutAName");
  const list = (name: (subject: AwaySubject) => string) => {
    const more = subjectCount - subjects.length;
    return joined([...subjects.map(name), ...(more > 0 ? [t("report.more", { more })] : [])]);
  };
  const nations = () => list((s) => nation(s.nation));
  const provinces = () => list((s) => province(s.province));
  /** "Kent (to France)", with the nation only if it is known. */
  const places = (
    text: "report.placeTo" | "report.placeBy" | "report.placeFrom" | "report.placeOf",
  ) =>
    list((s) =>
      s.nation
        ? t(text, { place: province(s.province), nation: nation(s.nation) })
        : province(s.province),
    );
  /** "farm (3) and mill (2)" */
  const things = (name: (key: string) => string) =>
    list((s) => t("report.withTimes", { name: inText(name(s.thing)), times: s.times }));
  const goodsOf = (s: AwaySubject) => listAmounts([{ good: s.thing, amount: s.amount }], catalogue);
  const goods = () => list(goodsOf);
  const calls = () =>
    list((s) => t("report.against", { nation: nation(s.nation), enemy: nation(s.enemy) }));
  const near = () =>
    list((s) =>
      subjectCount > 1
        ? t("report.withTimes", { name: province(s.province), times: s.times })
        : province(s.province),
    );
  const lasted = () =>
    going
      ? t("report.forNow", { time: duration(line.lastedTicks) })
      : t("report.forButNoLonger", { time: duration(line.lastedTicks) });
  /** "an embargo on Mali, brought by France" */
  const resolutions = () =>
    list((s) => {
      const [whom, by] = [nation(s.nation), nation(s.enemy)];
      switch (line.resolution) {
        case ResolutionKind.CLAIM:
          return t("report.theClaimOfToAgainst", { by, province: province(s.province), whom });
        case ResolutionKind.EMBARGO:
          return t("report.anEmbargoOnBroughtBy", { whom, by });
        default:
          return t("report.aCondemnationOfBroughtBy", { whom, by });
      }
    });
  /** The same about the player. */
  const against = () =>
    list((s) => {
      const by = nation(s.enemy);
      switch (line.resolution) {
        case ResolutionKind.CLAIM:
          return t("report.theClaimOfTo", { by, province: province(s.province) });
        case ResolutionKind.EMBARGO:
          return t("report.anEmbargoOnYou", { by });
        default:
          return t("report.aCondemnationOfYou", { by });
      }
    });
  /** "The Reformation (Allow both)", with the choice only if there was one. */
  const history = () =>
    list(({ thing }) => {
      const choice = catalogue.history.info(thing)?.choices[line.choice - 1];
      const name = catalogue.history.event(thing);
      return choice ? t("report.withChoice", { name, choice: choice.name }) : name;
    });

  switch (line.event) {
    case AwayEvent.WAR_DECLARED:
      return t("report.warDeclaredOnYouBy", { nations: nations() });
    case AwayEvent.WAR_NOTICE:
      return t("report.noticeOfWarGivenToYou", { nations: nations() });
    case AwayEvent.WAR_JOINED: {
      const wars = list((s) =>
        s.nation
          ? t("report.againstAtTheSideOf", { enemy: nation(s.enemy), nation: nation(s.nation) })
          : t("report.againstOne", { enemy: nation(s.enemy) }),
      );
      return rule
        ? t("report.yourRuleJoined", { rule, count: subjectCount, wars })
        : t("report.youJoined", { count: subjectCount, wars });
    }
    case AwayEvent.CALL_WAITING:
      return t("report.toWarWaitForYourAnswer", { count: subjectCount, calls: calls() });
    case AwayEvent.CALL_MISSED:
      return t("report.toWarWithoutAnAnswerFrom", { count: times, calls: calls() });
    case AwayEvent.TOWN_LOST:
      return t("report.townsLost", { count: times, places: places("report.placeTo") });
    case AwayEvent.PROVINCE_LOST:
      return t("report.provincesLost", { count: times, places: places("report.placeTo") });
    case AwayEvent.CAPITAL_BESIEGED:
      return t("report.yourCapitalUnderSiege", {
        lasted: lasted(),
        places: places("report.placeBy"),
      });
    case AwayEvent.INSOLVENCY:
      return t("report.yourNationInsolvent", { lasted: lasted() });
    case AwayEvent.BANKRUPTCY:
      return t("report.yourNationBankrupt", { lasted: lasted() });
    case AwayEvent.LIQUIDATED:
      return t("report.yourGoodsWereSoldToAvert", {
        times: Math.max(1, times),
        amount: formatMoney(subjects.reduce((sum, s) => sum + s.amount, 0n)),
      });
    case AwayEvent.NATION_ELIMINATED:
      return t("report.lostTheGame", { nations: nations() });
    case AwayEvent.CONFERENCE_OPENED:
      return t("report.yourEnemiesOpenedAPeaceConference");
    case AwayEvent.DEMANDS_CHANGED:
      return t("report.theDemandsOfThePeaceConference");
    case AwayEvent.CONFERENCE_LOST:
      return t("report.thePeaceConferenceOnYouEnded");
    case AwayEvent.BECAME_VASSAL:
      return t("report.youBecameTheVassalOf", { nations: nations() });
    case AwayEvent.WAS_ANNEXED:
      return t("report.yourNationWasAnnexedByAnd", { nations: nations() });
    case AwayEvent.LOAN_DEFAULT:
      return reason === AwayReason.OWN_DEBT
        ? t("report.youAreInDefaultOnLoans", { nations: nations() })
        : t("report.loansFromYouInDefault", { nations: nations() });
    case AwayEvent.TOWN_BESIEGED:
      return t("report.underSiege", {
        count: subjectCount,
        lasted: lasted(),
        places: places("report.placeBy"),
      });
    case AwayEvent.PORT_BLOCKADED:
      return t("report.blockaded", {
        count: subjectCount,
        lasted: lasted(),
        places: places("report.placeBy"),
      });
    case AwayEvent.CARGO_LOST: {
      const goods = list((s) =>
        s.nation
          ? t("report.placeTo", { place: goodsOf(s), nation: nation(s.nation) })
          : goodsOf(s),
      );
      return t("report.cargoOnItsWayToYou", { times: Math.max(1, times), goods });
    }
    case AwayEvent.CARGO_CAPTURED:
      return t("report.yourShipsCapturedCargo", { times: Math.max(1, times), goods: goods() });
    case AwayEvent.TOWN_TAKEN:
      return t("report.townsTaken", { count: times, places: places("report.placeFrom") });
    case AwayEvent.TOWN_BACK:
      return t("report.townsFreed", { count: times, places: places("report.placeFrom") });
    case AwayEvent.TOWN_LEFT:
      return t("report.thatYouOccupyNoMore", { count: times, places: places("report.placeOf") });
    case AwayEvent.PROVINCE_GAINED:
      return t("report.provincesGained", { count: times, provinces: provinces() });
    case AwayEvent.MINOR_JOINED:
      return t("report.joinedYou", { count: times, nations: nations() });
    case AwayEvent.MINOR_LOST:
      return t("report.joinedAnotherNation", { count: times, nations: nations() });
    case AwayEvent.PEACE_MADE:
      return t("report.peaceWith", { nations: nations() });
    case AwayEvent.TREATY_SIGNED:
      return rule
        ? t("report.yourRuleAccepted", { rule, count: times, nations: nations() })
        : t("report.treatiesSigned", { count: times, nations: nations() });
    case AwayEvent.TREATY_BROKEN:
      return t("report.treatiesWithYouBrokenBy", { nations: nations() });
    case AwayEvent.TREATY_ENDED:
      return t("report.treatiesEnded", { count: times, nations: nations() });
    case AwayEvent.PROPOSAL_WAITING:
      return reason === AwayReason.COUNTER
        ? t("report.anotherProposalInsteadOfYoursWaits", { nations: nations() })
        : t("report.forYourAnswer", {
            count: subjectCount,
            nations: nations(),
          });
    case AwayEvent.PROPOSAL_MISSED:
      return t("report.lapsedWithoutAnAnswerFromYou", { count: times, nations: nations() });
    case AwayEvent.PROPOSAL_DECLINED:
      return t("report.ofYoursDeclined", { count: times, nations: nations() });
    case AwayEvent.PROPOSAL_LAPSED:
      return t("report.ofYoursLapsedWithoutAnAnswer", { count: times, nations: nations() });
    case AwayEvent.PROPOSAL_CLOSED:
      return t("report.ofYoursClosed", { count: times, nations: nations() });
    case AwayEvent.CONFERENCE_OPEN:
      return t("report.peaceConferenceThatYouCouldJoin", { nations: nations() });
    case AwayEvent.CONFERENCE_OVER:
      return t(CONFERENCE_ENDS[reason] ?? "report.conferenceWithoutAResult", {
        nations: nations(),
      });
    case AwayEvent.VASSAL_GAINED:
      return t("report.vassalsGained", { count: times, nations: nations() });
    case AwayEvent.VASSAL_LOST:
      return reason === AwayReason.BROKE_AWAY
        ? t("report.vassalsThatBrokeAwayFromYou", { nations: nations() })
        : reason === AwayReason.UNPROTECTED
          ? t("report.vassalsThatLeftYouBecauseYou", { nations: nations() })
          : t("report.vassalsLost", { count: times, nations: nations() });
    case AwayEvent.OVERLORD_LOST:
      return reason === AwayReason.UNPROTECTED
        ? t("report.youAreFreeOfWhoDid", { nations: nations() })
        : t("report.youAreNoLongerTheVassal", { nations: nations() });
    case AwayEvent.NATION_ANNEXED:
      return t("report.youAnnexed", { nations: nations() });
    case AwayEvent.UNITS_LOST:
      return t("report.lostNear", { count: times, places: near() });
    case AwayEvent.HUNGER:
      return t("report.hunger", { lasted: lasted(), provinces: provinces() });
    case AwayEvent.UNREST:
      return t("report.highUnrest", { lasted: lasted(), provinces: provinces() });
    case AwayEvent.SUBSIDY_STOPPED:
      return reason === AwayReason.OWN_DEBT
        ? t("report.subsidiesThatYouCouldNotPay", { nations: nations() })
        : t("report.subsidiesThatYouNoLongerGet", { nations: nations() });
    case AwayEvent.RULE_FAILED: {
      const about = aboutRule(line, catalogue);
      return t("report.yourRuleFailed", {
        rule,
        about,
        lasted: lasted(),
        outcome: outcomeWords(line.outcome),
      });
    }
    case AwayEvent.THIRD_ANNEXED:
      return t("report.annexed", {
        list: list((s) => t("report.by", { nation: nation(s.nation), enemy: nation(s.enemy) })),
      });
    case AwayEvent.TECHNOLOGY_LEARNED:
      return t("report.learned", {
        count: times,
        list: list((s) => catalogue.knowledge.tech(s.thing)),
      });
    case AwayEvent.SURVEY_FIND:
      return t("report.foundBySurveys", {
        list: list((s) =>
          t("report.in", {
            good: inText(catalogue.good(s.thing)),
            province: province(s.province),
          }),
        ),
      });
    case AwayEvent.SPY_CAUGHT:
      return t("report.caught", {
        count: times,
        list: list((s) =>
          t("report.in2", { nation: nation(s.nation), province: province(s.province) }),
        ),
      });
    case AwayEvent.SPY_LOST:
      return t("report.ofYoursCaughtBy", {
        count: times,
        nations: nations(),
      });
    case AwayEvent.MISSION_DONE:
      return t(MISSION_ENDS[line.spyOutcome] ?? "report.spiesFailed", {
        mission: MISSIONS[line.mission],
        times: Math.max(1, times),
        list: list((s) => (s.province ? province(s.province) : nation(s.nation))),
      });
    case AwayEvent.UNITS_ATTACKED:
      return t("report.yourUnitsWereAttackedNear", { provinces: provinces() });
    case AwayEvent.BUILDING_FINISHED:
      return t("report.finished", {
        count: times,
        buildings: things(catalogue.building),
      });
    case AwayEvent.UNITS_RAISED:
      return t("report.recruited", {
        count: times,
        units: things(catalogue.knowledge.unit),
      });
    case AwayEvent.GOODS_BOUGHT:
      return t("report.bought", { goods: goods() });
    case AwayEvent.GOODS_SOLD:
      return t("report.sold", { goods: goods() });
    case AwayEvent.WORKERS_TRAINED: {
      const count = subjects.reduce((sum, s) => sum + Number(s.amount), 0);
      return line.level === WorkerLevel.MASTER
        ? t("report.mastersTrained", { count })
        : t("report.artisansTrained", { count });
    }
    case AwayEvent.RULE_ACTED: {
      const about = aboutRule(line, catalogue);
      return t("report.yourRuleActed", {
        rule,
        about,
        times: Math.max(1, times),
      });
    }
    case AwayEvent.CONGRESS_VOTE:
      return t("report.theCongressWaitsForYourVote", { resolutions: resolutions() });
    case AwayEvent.CONGRESS_ACCUSED:
      return t("report.theCongressVotedOn", { against: against() });
    case AwayEvent.CONGRESS_AGAINST:
      return t("report.theCongressAdopted", { against: against() });
    case AwayEvent.CONGRESS_DECIDED:
      return t(CONGRESS_ENDS[reason] ?? "report.voteWithoutAResult", {
        resolutions: resolutions(),
      });
    case AwayEvent.CONGRESS_EMBARGO_OVER:
      return t("report.theEmbargoOfTheCongressOn");
    case AwayEvent.HISTORY_QUESTION:
      return t("report.waitingForYourDecision", { history: history() });
    case AwayEvent.HISTORY_HAPPENED:
      return t("report.history2", { history: history() });
    case AwayEvent.HISTORY_DECIDED:
      return line.reason === AwayReason.BY_DEFAULT
        ? t("report.notDecidedInTimeSoThis", { history: history() })
        : t("report.youDecided", { history: history() });
    default:
      return t("report.somethingThatThisPageDoesNot");
  }
}

/** What a rule does and with what: "Buy a good: grain, Kent". */
function aboutRule(
  { ruleKind, subjects }: Pick<AwayLine, "ruleKind" | "subjects">,
  catalogue: Names["catalogue"],
): string {
  const about = subjects.map((subject) => namesIn(subject, catalogue)).find(Boolean);
  const kind = RULES[ruleKind];
  return about ? t("report.ruleAbout", { kind, about }) : kind;
}

function namesIn({ thing, province }: AwaySubject, catalogue: Names["catalogue"]): string {
  const names = [];
  if (thing) {
    const name = catalogue.goods.includes(thing) ? catalogue.good : catalogue.knowledge.unit;
    names.push(inText(name(thing)));
  }
  if (province) {
    names.push(catalogue.province(province));
  }
  return formatFacts(names, ", ");
}

/** What the counts below the lines say, for one and for many. */
const COUNTS = {
  [AwayEvent.UNSPECIFIED]: "report.countEvent",
  [AwayEvent.WAR_DECLARED]: "report.countDeclarationOfWar",
  [AwayEvent.WAR_NOTICE]: "report.countNoticeOfWar",
  [AwayEvent.WAR_JOINED]: "report.countWarJoined",
  [AwayEvent.CALL_WAITING]: "report.countCallToWarThatWaits",
  [AwayEvent.CALL_MISSED]: "report.countCallToWarMissed",
  [AwayEvent.TOWN_LOST]: "report.countTownLost",
  [AwayEvent.PROVINCE_LOST]: "report.countProvinceLost",
  [AwayEvent.CAPITAL_BESIEGED]: "report.countSiegeOfYourCapital",
  [AwayEvent.INSOLVENCY]: "report.countInsolvency",
  [AwayEvent.BANKRUPTCY]: "report.countBankruptcy",
  [AwayEvent.LIQUIDATED]: "report.countSaleOfYourGoodsForDebts",
  [AwayEvent.NATION_ELIMINATED]: "report.countNationThatLostTheGame",
  [AwayEvent.CONGRESS_VOTE]: "report.countVoteThatWaitsForYou",
  [AwayEvent.CONGRESS_ACCUSED]: "report.countVoteOnYou",
  [AwayEvent.CONGRESS_AGAINST]: "report.countResolutionAgainstYou",
  [AwayEvent.CONGRESS_DECIDED]: "report.countVoteOfTheCongress2",
  [AwayEvent.HISTORY_QUESTION]: "report.countDecisionThatWaitsForYou",
  [AwayEvent.HISTORY_HAPPENED]: "report.countHistoricalEvent",
  [AwayEvent.HISTORY_DECIDED]: "report.countDecisionOnHistory",
  [AwayEvent.CONGRESS_EMBARGO_OVER]: "report.countEndOfAnEmbargoOnYou",
  [AwayEvent.CONFERENCE_OPENED]: "report.countPeaceConferenceOnYou",
  [AwayEvent.DEMANDS_CHANGED]: "report.countChangeOfTheDemandsOnYou",
  [AwayEvent.CONFERENCE_LOST]: "report.countPeaceThatWasForcedOnYou",
  [AwayEvent.BECAME_VASSAL]: "report.countOverlordGained",
  [AwayEvent.WAS_ANNEXED]: "report.countAnnexationOfYourNation",
  [AwayEvent.LOAN_DEFAULT]: "report.countLoanInDefault",
  [AwayEvent.TOWN_BESIEGED]: "report.countSiegeOfATown",
  [AwayEvent.PORT_BLOCKADED]: "report.countBlockadeOfAPort",
  [AwayEvent.CARGO_LOST]: "report.countShipmentLostToAFleet",
  [AwayEvent.CARGO_CAPTURED]: "report.countShipmentCaptured",
  [AwayEvent.TOWN_TAKEN]: "report.countTownTaken",
  [AwayEvent.TOWN_BACK]: "report.countTownFreed",
  [AwayEvent.TOWN_LEFT]: "report.countTownNoLongerOccupied",
  [AwayEvent.PROVINCE_GAINED]: "report.countProvinceGained",
  [AwayEvent.MINOR_JOINED]: "report.countMinorNationGained",
  [AwayEvent.MINOR_LOST]: "report.countMinorNationLostToAnother",
  [AwayEvent.PEACE_MADE]: "report.countPeaceMade",
  [AwayEvent.TREATY_SIGNED]: "report.countTreatySigned",
  [AwayEvent.TREATY_BROKEN]: "report.countBrokenTreaty",
  [AwayEvent.TREATY_ENDED]: "report.countTreatyEnded",
  [AwayEvent.PROPOSAL_WAITING]: "report.countProposalThatWaits",
  [AwayEvent.PROPOSAL_MISSED]: "report.countProposalMissed",
  [AwayEvent.PROPOSAL_DECLINED]: "report.countProposalDeclined",
  [AwayEvent.PROPOSAL_LAPSED]: "report.countProposalLapsed",
  [AwayEvent.PROPOSAL_CLOSED]: "report.countProposalClosed",
  [AwayEvent.CONFERENCE_OPEN]: "report.countPeaceConferenceToJoin",
  [AwayEvent.CONFERENCE_OVER]: "report.countPeaceConferenceOver",
  [AwayEvent.VASSAL_GAINED]: "report.countVassalGained",
  [AwayEvent.VASSAL_LOST]: "report.countVassalLost",
  [AwayEvent.OVERLORD_LOST]: "report.countOverlordLost",
  [AwayEvent.NATION_ANNEXED]: "report.countNationAnnexed",
  [AwayEvent.UNITS_LOST]: "report.countUnitLost",
  [AwayEvent.HUNGER]: "report.countTimeOfHunger",
  [AwayEvent.UNREST]: "report.countTimeOfUnrest",
  [AwayEvent.SUBSIDY_STOPPED]: "report.countSubsidyStopped",
  [AwayEvent.RULE_FAILED]: "report.countFailureOfARule",
  [AwayEvent.THIRD_ANNEXED]: "report.countAnnexationByOthers",
  [AwayEvent.TECHNOLOGY_LEARNED]: "report.countTechnologyLearned",
  [AwayEvent.SURVEY_FIND]: "report.countFindOfASurvey",
  [AwayEvent.SPY_CAUGHT]: "report.countForeignSpyCaught",
  [AwayEvent.SPY_LOST]: "report.countSpyOfYoursCaught",
  [AwayEvent.MISSION_DONE]: "report.countMissionOfYourSpies",
  [AwayEvent.UNITS_ATTACKED]: "report.countAttackOnYourUnits",
  [AwayEvent.BUILDING_FINISHED]: "report.countBuildingFinished",
  [AwayEvent.UNITS_RAISED]: "report.countUnitRecruited",
  [AwayEvent.GOODS_BOUGHT]: "report.countPurchase",
  [AwayEvent.GOODS_SOLD]: "report.countSale",
  [AwayEvent.WORKERS_TRAINED]: "report.countGroupOfWorkersTrained",
  [AwayEvent.RULE_ACTED]: "report.countActOfARule",
} as const satisfies Record<AwayEvent, MessageKey>;

/** What is not in the lines, or empty: "And 14 buildings finished, 40 purchases." */
export function describeRest({
  rest,
  others,
}: {
  rest: readonly Pick<AwayCount, "event" | "times">[];
  others: number;
}): string {
  const words = ({ event, times }: Pick<AwayCount, "event" | "times">) =>
    t(COUNTS[event] ?? COUNTS[AwayEvent.UNSPECIFIED], { count: times });
  const parts = rest.map(words);
  if (others > 0) {
    parts.push(t("report.countOtherEvents", { count: others }));
  }
  return parts.length > 0 ? t("report.and", { parts: joined(parts) }) : "";
}

/** Says in plain words what happened while the player was away. All words of the report are here. */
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
import { formatAmount, formatMoney } from "../economy/amounts";
import { joined } from "../economy/catalogue";
import { KIND_NAMES, outcomeWords } from "../orders/words";
import { formatMinutes, formatTicks, TICKS_PER_MINUTE } from "../technology/time";

export const TITLE = "While you were away";
export const CONTINUE = "Continue";

const MINUTES_PER_DAY = 24 * 60;

/** A length of time in the largest units that matter: "3 days 4 h". */
function duration(ticks: number): string {
  const minutes = Math.floor(ticks / TICKS_PER_MINUTE);
  if (minutes < 1) {
    return "a moment";
  }
  const days = Math.floor(minutes / MINUTES_PER_DAY);
  if (days === 0) {
    return formatTicks(minutes * TICKS_PER_MINUTE);
  }
  const hours = Math.floor((minutes % MINUTES_PER_DAY) / 60);
  return `${count(days, "day")}${hours > 0 ? ` ${formatMinutes(hours * 60)}` : ""}`;
}

const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`;

/** Who looked after the nation meanwhile, if somebody did, with a space before it. */
const describeCaretaker = ({ caretakerSinceTick, toTick }: AwayReport) =>
  caretakerSinceTick > 0
    ? ` A caretaker looked after your nation for the last ${duration(toTick - caretakerSinceTick)}, until you came back.`
    : "";

export function describeAbsence(report: AwayReport): string {
  const { lastVisitTick, fromTick, toTick } = report;
  const away = `The match went on for ${duration(toTick - lastVisitTick)}.${describeCaretaker(report)}`;
  return fromTick > lastVisitTick
    ? `${away} This is about the last ${duration(toTick - fromTick)}.`
    : away;
}

/** For a report without a line. */
export const describeQuiet = (report: AwayReport) =>
  `Nothing happened while you were away (${duration(report.toTick - report.lastVisitTick)}).${describeCaretaker(report)}`;

/** The importance as a mark that needs no colour, and as a word. */
export const IMPORTANCE: Readonly<Record<AwayImportance, readonly [mark: string, word: string]>> = {
  [AwayImportance.UNSPECIFIED]: ["·", "Minor"],
  [AwayImportance.MINOR]: ["·", "Minor"],
  [AwayImportance.NORMAL]: ["•", "News"],
  [AwayImportance.IMPORTANT]: ["!", "Important"],
  [AwayImportance.CRITICAL]: ["!!", "Critical"],
};

/** When it happened last. */
export function describeAge({ lastTick, going }: AwayLine, { toTick }: AwayReport): string {
  return going ? "now" : `${duration(toTick - lastTick)} ago`;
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
  [SpyMission.UNSPECIFIED]: "a mission",
  [SpyMission.SCOUT]: "scouting",
  [SpyMission.STEAL_TECHNOLOGY]: "stealing a technology",
  [SpyMission.SABOTAGE]: "sabotage",
  [SpyMission.COUNTER_SPY]: "counter-spying",
};

const MISSION_ENDS: Partial<Record<SpyOutcome, string>> = {
  [SpyOutcome.SUCCESS]: "succeeded",
  [SpyOutcome.FOUND_NOTHING]: "found nothing",
};

const CONFERENCE_ENDS: Partial<Record<AwayReason, string>> = {
  [AwayReason.PEACE]: "ended with peace for you",
  [AwayReason.PEACE_WITHOUT_US]: "ended with peace for others, but not for you",
  [AwayReason.REFUSED]: "ended, because the demands were refused",
};

const CONGRESS_ENDS: Partial<Record<AwayReason, string>> = {
  [AwayReason.ADOPTED]: "adopted",
  [AwayReason.REJECTED]: "rejected",
};

/** One line of the report as a sentence. */
export function describeLine(line: AwayLine, { catalogue, nationName }: Names): string {
  const { times, going, rule, reason, subjects, subjectCount } = line;
  const nation = (key: string) => (key ? nationName(key) : "an unknown nation");
  const province = (key: string) => (key ? catalogue.province(key) : "a place without a name");
  const list = (name: (subject: AwaySubject) => string) => {
    const more = subjectCount - subjects.length;
    return joined([...subjects.map(name), ...(more > 0 ? [`${more} more`] : [])]);
  };
  const nations = () => list((s) => nation(s.nation));
  const provinces = () => list((s) => province(s.province));
  /** "Kent (to France)", with the nation only if it is known. */
  const places = (word: string) =>
    list((s) => province(s.province) + (s.nation ? ` (${word} ${nation(s.nation)})` : ""));
  /** "farm (3) and mill (2)" */
  const things = (name: (key: string) => string) =>
    list((s) => `${name(s.thing).toLowerCase()} (${s.times})`);
  const goods = (more: (subject: AwaySubject) => string = () => "") =>
    list((s) => `${formatAmount(s.amount)} ${catalogue.good(s.thing).toLowerCase()}${more(s)}`);
  const calls = () => list((s) => `${nation(s.nation)} against ${nation(s.enemy)}`);
  const near = () =>
    list((s) => `${province(s.province)}${subjectCount > 1 ? ` (${s.times})` : ""}`);
  const lasted = () =>
    going
      ? `for ${duration(line.lastedTicks)} now`
      : `for ${duration(line.lastedTicks)}, but no longer`;
  /** "an embargo on Mali, brought by France" */
  const resolutions = () =>
    list((s) => {
      const [whom, by] = [nation(s.nation), nation(s.enemy)];
      switch (line.resolution) {
        case ResolutionKind.CLAIM:
          return `the claim of ${by} to ${province(s.province)}, against ${whom}`;
        case ResolutionKind.EMBARGO:
          return `an embargo on ${whom}, brought by ${by}`;
        default:
          return `a condemnation of ${whom}, brought by ${by}`;
      }
    });
  /** The same about the player. */
  const against = () =>
    list((s) =>
      line.resolution === ResolutionKind.CLAIM
        ? `the claim of ${nation(s.enemy)} to ${province(s.province)}`
        : `${line.resolution === ResolutionKind.EMBARGO ? "an embargo on you" : "a condemnation of you"}, brought by ${nation(s.enemy)}`,
    );
  /** "The Reformation (Allow both)", with the choice only if there was one. */
  const history = () =>
    list(({ thing }) => {
      const choice = catalogue.history.info(thing)?.choices[line.choice - 1];
      return catalogue.history.event(thing) + (choice ? ` (${choice.name})` : "");
    });
  const often = times > 1 ? ` ${times} times` : "";
  const single = subjectCount === 1;

  switch (line.event) {
    case AwayEvent.WAR_DECLARED:
      return `War declared on you by ${nations()}`;
    case AwayEvent.WAR_NOTICE:
      return `Notice of war given to you by ${nations()}`;
    case AwayEvent.WAR_JOINED: {
      const wars = list(
        (s) => `against ${nation(s.enemy)}${s.nation ? ` at the side of ${nation(s.nation)}` : ""}`,
      );
      return `${rule ? `Your rule ${rule}` : "You"} joined ${single ? "a war" : "wars"} ${wars}`;
    }
    case AwayEvent.CALL_WAITING:
      return `${single ? "A call" : "Calls"} to war wait${single ? "s" : ""} for your answer: ${calls()}`;
    case AwayEvent.CALL_MISSED:
      return `${count(times, "call")} to war without an answer from you: ${calls()}`;
    case AwayEvent.TOWN_LOST:
      return `${count(times, "town")} lost: ${places("to")}`;
    case AwayEvent.PROVINCE_LOST:
      return `${count(times, "province")} lost: ${places("to")}`;
    case AwayEvent.CAPITAL_BESIEGED:
      return `Your capital under siege ${lasted()}: ${places("by")}`;
    case AwayEvent.INSOLVENCY:
      return `Your nation insolvent ${lasted()}`;
    case AwayEvent.BANKRUPTCY:
      return `Your nation bankrupt ${lasted()}`;
    case AwayEvent.LIQUIDATED:
      return `Your goods were sold${often} to avert a bankruptcy, for ${formatMoney(
        subjects.reduce((sum, s) => sum + s.amount, 0n),
      )}`;
    case AwayEvent.NATION_ELIMINATED:
      return `Lost the game: ${nations()}`;
    case AwayEvent.CONFERENCE_OPENED:
      return "Your enemies opened a peace conference on you";
    case AwayEvent.DEMANDS_CHANGED:
      return "The demands of the peace conference on you changed";
    case AwayEvent.CONFERENCE_LOST:
      return "The peace conference on you ended with the peace that it demanded";
    case AwayEvent.BECAME_VASSAL:
      return `You became the vassal of ${nations()}`;
    case AwayEvent.WAS_ANNEXED:
      return `Your nation was annexed by ${nations()} and exists no more`;
    case AwayEvent.LOAN_DEFAULT:
      return reason === AwayReason.OWN_DEBT
        ? `You are in default on loans from ${nations()}`
        : `Loans from you in default: ${nations()}`;
    case AwayEvent.TOWN_BESIEGED:
      return `${single ? "Town" : "Towns"} under siege ${lasted()}: ${places("by")}`;
    case AwayEvent.PORT_BLOCKADED:
      return `${single ? "Port" : "Ports"} blockaded ${lasted()}: ${places("by")}`;
    case AwayEvent.CARGO_LOST: {
      const by = (s: AwaySubject) => (s.nation ? ` (to ${nation(s.nation)})` : "");
      return `Cargo on its way to you captured${often}: ${goods(by)}`;
    }
    case AwayEvent.CARGO_CAPTURED:
      return `Your ships captured cargo${often}: ${goods()}`;
    case AwayEvent.TOWN_TAKEN:
      return `${count(times, "town")} taken: ${places("from")}`;
    case AwayEvent.TOWN_BACK:
      return `${count(times, "town")} freed: ${places("from")}`;
    case AwayEvent.TOWN_LEFT:
      return `${count(times, "town")} that you occupy no more: ${places("of")}`;
    case AwayEvent.PROVINCE_GAINED:
      return `${count(times, "province")} gained: ${provinces()}`;
    case AwayEvent.MINOR_JOINED:
      return `${count(times, "minor nation")} joined you: ${nations()}`;
    case AwayEvent.MINOR_LOST:
      return `${count(times, "minor nation")} joined another nation: ${nations()}`;
    case AwayEvent.PEACE_MADE:
      return `Peace with ${nations()}`;
    case AwayEvent.TREATY_SIGNED:
      return rule
        ? `Your rule ${rule} accepted ${count(times, "treaty", "treaties")}: ${nations()}`
        : `${count(times, "treaty", "treaties")} signed: ${nations()}`;
    case AwayEvent.TREATY_BROKEN:
      return `Treaties with you broken by ${nations()}`;
    case AwayEvent.TREATY_ENDED:
      return `${count(times, "treaty", "treaties")} ended: ${nations()}`;
    case AwayEvent.PROPOSAL_WAITING:
      return reason === AwayReason.COUNTER
        ? `Another proposal instead of yours waits for your answer: ${nations()}`
        : `${single ? "A proposal waits" : "Proposals wait"} for your answer: ${nations()}`;
    case AwayEvent.PROPOSAL_MISSED:
      return `${count(times, "proposal")} lapsed without an answer from you: ${nations()}`;
    case AwayEvent.PROPOSAL_DECLINED:
      return `${count(times, "proposal")} of yours declined: ${nations()}`;
    case AwayEvent.PROPOSAL_LAPSED:
      return `${count(times, "proposal")} of yours lapsed without an answer: ${nations()}`;
    case AwayEvent.PROPOSAL_CLOSED:
      return `${count(times, "proposal")} of yours closed: ${nations()}`;
    case AwayEvent.CONFERENCE_OPEN:
      return `Peace conference that you could join: on ${nations()}`;
    case AwayEvent.CONFERENCE_OVER:
      return `The peace conference on ${nations()} ${CONFERENCE_ENDS[reason] ?? "ended without a result"}`;
    case AwayEvent.VASSAL_GAINED:
      return `${count(times, "vassal")} gained: ${nations()}`;
    case AwayEvent.VASSAL_LOST:
      return reason === AwayReason.BROKE_AWAY
        ? `Vassals that broke away from you: ${nations()}`
        : reason === AwayReason.UNPROTECTED
          ? `Vassals that left you, because you did not protect them: ${nations()}`
          : `${count(times, "vassal")} lost: ${nations()}`;
    case AwayEvent.OVERLORD_LOST:
      return reason === AwayReason.UNPROTECTED
        ? `You are free of ${nations()}, who did not protect you`
        : `You are no longer the vassal of ${nations()}`;
    case AwayEvent.NATION_ANNEXED:
      return `You annexed ${nations()}`;
    case AwayEvent.UNITS_LOST:
      return `${count(times, "unit")} lost near ${near()}`;
    case AwayEvent.HUNGER:
      return `Hunger ${lasted()}: ${provinces()}`;
    case AwayEvent.UNREST:
      return `High unrest ${lasted()}: ${provinces()}`;
    case AwayEvent.SUBSIDY_STOPPED:
      return reason === AwayReason.OWN_DEBT
        ? `Subsidies that you could not pay: ${nations()}`
        : `Subsidies that you no longer get: ${nations()}`;
    case AwayEvent.RULE_FAILED: {
      const about = subjects.map((s) => aboutRule(s, catalogue)).find(Boolean) ?? "";
      return `Your rule ${rule} (${RULES[line.ruleKind]}${about}) failed ${lasted()}: ${outcomeWords(line.outcome)}`;
    }
    case AwayEvent.THIRD_ANNEXED:
      return `Annexed: ${list((s) => `${nation(s.nation)} by ${nation(s.enemy)}`)}`;
    case AwayEvent.TECHNOLOGY_LEARNED:
      return `${count(times, "technology", "technologies")} learned: ${list((s) => catalogue.knowledge.tech(s.thing))}`;
    case AwayEvent.SURVEY_FIND:
      return `Found by surveys: ${list((s) => `${catalogue.good(s.thing).toLowerCase()} in ${province(s.province)}`)}`;
    case AwayEvent.SPY_CAUGHT:
      return `${count(times, "foreign spy", "foreign spies")} caught: ${list((s) => `${nation(s.nation)} in ${province(s.province)}`)}`;
    case AwayEvent.SPY_LOST:
      return `${count(times, "spy", "spies")} of yours caught by ${nations()}`;
    case AwayEvent.MISSION_DONE:
      return `Spies: ${MISSIONS[line.mission]} ${MISSION_ENDS[line.spyOutcome] ?? "failed"}${often}: ${list(
        (s) => (s.province ? province(s.province) : nation(s.nation)),
      )}`;
    case AwayEvent.UNITS_ATTACKED:
      return `Your units were attacked near ${provinces()}`;
    case AwayEvent.BUILDING_FINISHED:
      return `${count(times, "building")} finished: ${things(catalogue.building)}`;
    case AwayEvent.UNITS_RAISED:
      return `${count(times, "unit")} recruited: ${things(catalogue.knowledge.unit)}`;
    case AwayEvent.GOODS_BOUGHT:
      return `Bought: ${goods()}`;
    case AwayEvent.GOODS_SOLD:
      return `Sold: ${goods()}`;
    case AwayEvent.WORKERS_TRAINED: {
      const level = line.level === WorkerLevel.MASTER ? "master" : "artisan";
      return `${count(
        subjects.reduce((sum, s) => sum + Number(s.amount), 0),
        level,
      )} trained`;
    }
    case AwayEvent.RULE_ACTED: {
      const about = subjects.map((s) => aboutRule(s, catalogue)).find(Boolean) ?? "";
      return `Your rule ${rule} (${RULES[line.ruleKind]}${about}) acted${often || " once"}`;
    }
    case AwayEvent.CONGRESS_VOTE:
      return `The Congress waits for your vote: ${resolutions()}`;
    case AwayEvent.CONGRESS_ACCUSED:
      return `The Congress voted on ${against()}`;
    case AwayEvent.CONGRESS_AGAINST:
      return `The Congress adopted ${against()}`;
    case AwayEvent.CONGRESS_DECIDED:
      return `Vote of the Congress ${CONGRESS_ENDS[reason] ?? "ended without a result"}: ${resolutions()}`;
    case AwayEvent.CONGRESS_EMBARGO_OVER:
      return "The embargo of the Congress on you ended";
    case AwayEvent.HISTORY_QUESTION:
      return `Waiting for your decision: ${history()}`;
    case AwayEvent.HISTORY_HAPPENED:
      return `History: ${history()}`;
    case AwayEvent.HISTORY_DECIDED:
      return line.reason === AwayReason.BY_DEFAULT
        ? `Not decided in time, so this applied: ${history()}`
        : `You decided: ${history()}`;
    default:
      return "Something that this page does not know. Reload the page to see it.";
  }
}

/** What a rule is about besides its kind: ": grain, Kent". */
function aboutRule({ thing, province }: AwaySubject, catalogue: Names["catalogue"]): string {
  const names = [];
  if (thing) {
    const name = catalogue.goods.includes(thing) ? catalogue.good : catalogue.knowledge.unit;
    names.push(name(thing).toLowerCase());
  }
  if (province) {
    names.push(catalogue.province(province));
  }
  return names.length > 0 ? `: ${names.join(", ")}` : "";
}

/** What the counts below the lines say, for one and for many. */
const COUNTS: Readonly<Record<AwayEvent, readonly [one: string, many: string]>> = {
  [AwayEvent.UNSPECIFIED]: ["event", "events"],
  [AwayEvent.WAR_DECLARED]: ["declaration of war", "declarations of war"],
  [AwayEvent.WAR_NOTICE]: ["notice of war", "notices of war"],
  [AwayEvent.WAR_JOINED]: ["war joined", "wars joined"],
  [AwayEvent.CALL_WAITING]: ["call to war that waits", "calls to war that wait"],
  [AwayEvent.CALL_MISSED]: ["call to war missed", "calls to war missed"],
  [AwayEvent.TOWN_LOST]: ["town lost", "towns lost"],
  [AwayEvent.PROVINCE_LOST]: ["province lost", "provinces lost"],
  [AwayEvent.CAPITAL_BESIEGED]: ["siege of your capital", "sieges of your capital"],
  [AwayEvent.INSOLVENCY]: ["insolvency", "insolvencies"],
  [AwayEvent.BANKRUPTCY]: ["bankruptcy", "bankruptcies"],
  [AwayEvent.LIQUIDATED]: ["sale of your goods for debts", "sales of your goods for debts"],
  [AwayEvent.NATION_ELIMINATED]: ["nation that lost the game", "nations that lost the game"],
  [AwayEvent.CONGRESS_VOTE]: ["vote that waits for you", "votes that wait for you"],
  [AwayEvent.CONGRESS_ACCUSED]: ["vote on you", "votes on you"],
  [AwayEvent.CONGRESS_AGAINST]: ["resolution against you", "resolutions against you"],
  [AwayEvent.CONGRESS_DECIDED]: ["vote of the Congress", "votes of the Congress"],
  [AwayEvent.HISTORY_QUESTION]: ["decision that waits for you", "decisions that wait for you"],
  [AwayEvent.HISTORY_HAPPENED]: ["historical event", "historical events"],
  [AwayEvent.HISTORY_DECIDED]: ["decision on history", "decisions on history"],
  [AwayEvent.CONGRESS_EMBARGO_OVER]: ["end of an embargo on you", "ends of embargoes on you"],
  [AwayEvent.CONFERENCE_OPENED]: ["peace conference on you", "peace conferences on you"],
  [AwayEvent.DEMANDS_CHANGED]: ["change of the demands on you", "changes of the demands on you"],
  [AwayEvent.CONFERENCE_LOST]: ["peace that was forced on you", "peaces that were forced on you"],
  [AwayEvent.BECAME_VASSAL]: ["overlord gained", "overlords gained"],
  [AwayEvent.WAS_ANNEXED]: ["annexation of your nation", "annexations of your nation"],
  [AwayEvent.LOAN_DEFAULT]: ["loan in default", "loans in default"],
  [AwayEvent.TOWN_BESIEGED]: ["siege of a town", "sieges of towns"],
  [AwayEvent.PORT_BLOCKADED]: ["blockade of a port", "blockades of ports"],
  [AwayEvent.CARGO_LOST]: ["shipment lost to a fleet", "shipments lost to fleets"],
  [AwayEvent.CARGO_CAPTURED]: ["shipment captured", "shipments captured"],
  [AwayEvent.TOWN_TAKEN]: ["town taken", "towns taken"],
  [AwayEvent.TOWN_BACK]: ["town freed", "towns freed"],
  [AwayEvent.TOWN_LEFT]: ["town no longer occupied", "towns no longer occupied"],
  [AwayEvent.PROVINCE_GAINED]: ["province gained", "provinces gained"],
  [AwayEvent.MINOR_JOINED]: ["minor nation gained", "minor nations gained"],
  [AwayEvent.MINOR_LOST]: ["minor nation lost to another", "minor nations lost to others"],
  [AwayEvent.PEACE_MADE]: ["peace made", "peaces made"],
  [AwayEvent.TREATY_SIGNED]: ["treaty signed", "treaties signed"],
  [AwayEvent.TREATY_BROKEN]: ["broken treaty", "broken treaties"],
  [AwayEvent.TREATY_ENDED]: ["treaty ended", "treaties ended"],
  [AwayEvent.PROPOSAL_WAITING]: ["proposal that waits", "proposals that wait"],
  [AwayEvent.PROPOSAL_MISSED]: ["proposal missed", "proposals missed"],
  [AwayEvent.PROPOSAL_DECLINED]: ["proposal declined", "proposals declined"],
  [AwayEvent.PROPOSAL_LAPSED]: ["proposal lapsed", "proposals lapsed"],
  [AwayEvent.PROPOSAL_CLOSED]: ["proposal closed", "proposals closed"],
  [AwayEvent.CONFERENCE_OPEN]: ["peace conference to join", "peace conferences to join"],
  [AwayEvent.CONFERENCE_OVER]: ["peace conference over", "peace conferences over"],
  [AwayEvent.VASSAL_GAINED]: ["vassal gained", "vassals gained"],
  [AwayEvent.VASSAL_LOST]: ["vassal lost", "vassals lost"],
  [AwayEvent.OVERLORD_LOST]: ["overlord lost", "overlords lost"],
  [AwayEvent.NATION_ANNEXED]: ["nation annexed", "nations annexed"],
  [AwayEvent.UNITS_LOST]: ["unit lost", "units lost"],
  [AwayEvent.HUNGER]: ["time of hunger", "times of hunger"],
  [AwayEvent.UNREST]: ["time of unrest", "times of unrest"],
  [AwayEvent.SUBSIDY_STOPPED]: ["subsidy stopped", "subsidies stopped"],
  [AwayEvent.RULE_FAILED]: ["failure of a rule", "failures of rules"],
  [AwayEvent.THIRD_ANNEXED]: ["annexation by others", "annexations by others"],
  [AwayEvent.TECHNOLOGY_LEARNED]: ["technology learned", "technologies learned"],
  [AwayEvent.SURVEY_FIND]: ["find of a survey", "finds of surveys"],
  [AwayEvent.SPY_CAUGHT]: ["foreign spy caught", "foreign spies caught"],
  [AwayEvent.SPY_LOST]: ["spy of yours caught", "spies of yours caught"],
  [AwayEvent.MISSION_DONE]: ["mission of your spies", "missions of your spies"],
  [AwayEvent.UNITS_ATTACKED]: ["attack on your units", "attacks on your units"],
  [AwayEvent.BUILDING_FINISHED]: ["building finished", "buildings finished"],
  [AwayEvent.UNITS_RAISED]: ["unit recruited", "units recruited"],
  [AwayEvent.GOODS_BOUGHT]: ["purchase", "purchases"],
  [AwayEvent.GOODS_SOLD]: ["sale", "sales"],
  [AwayEvent.WORKERS_TRAINED]: ["group of workers trained", "groups of workers trained"],
  [AwayEvent.RULE_ACTED]: ["act of a rule", "acts of rules"],
};

/** What is not in the lines, or empty: "And 14 buildings finished, 40 purchases." */
export function describeRest({
  rest,
  others,
}: {
  rest: readonly Pick<AwayCount, "event" | "times">[];
  others: number;
}): string {
  const words = ({ event, times }: Pick<AwayCount, "event" | "times">) =>
    count(times, ...(COUNTS[event] ?? COUNTS[AwayEvent.UNSPECIFIED]));
  const parts = rest.map(words);
  if (others > 0) {
    parts.push(count(others, "other event"));
  }
  return parts.length > 0 ? `And ${joined(parts)}.` : "";
}

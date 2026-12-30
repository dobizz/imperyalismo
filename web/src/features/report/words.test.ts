import { expect, test } from "vitest";
import { ResolutionKind } from "../../net/gen/imperyalismo/v1/congress_pb";
import {
  AwayEvent,
  AwayImportance,
  AwayReason,
  AwayRuleKind,
  RuleOutcome,
  SpyMission,
  SpyOutcome,
  WorkerLevel,
} from "../../net/gen/imperyalismo/v1/server_pb";
import { newCatalogue } from "../economy/catalogue";
import { sentGovernance } from "../governance/testGovernance";
import { historyCatalogue } from "../history/testHistory";
import { HOUR, line, report, type SentLine } from "./testReport";
import {
  describeAbsence,
  describeAge,
  describeLine,
  describeQuiet,
  describeRest,
  IMPORTANCE,
} from "./words";

const names = {
  catalogue: newCatalogue({ ...sentGovernance, events: historyCatalogue.events ?? [] }),
  nationName: (key: string) => key.toUpperCase(),
};
const say = (event: AwayEvent, sent?: SentLine) => describeLine(line(event, sent), names);

const E = AwayEvent;
const bavaria = { subjects: [{ nation: "bavaria" }] };
const both = { subjects: [{ nation: "bavaria" }, { nation: "mali" }] };
const graz = { subjects: [{ nation: "bavaria", province: "graz" }] };
const plague = { subjects: [{ thing: "plague" }] };
const twoHours = { lastedTicks: 2 * HOUR };

const moved = { subjects: [{ nation: "mali", enemy: "bavaria" }] };
const claimed = {
  resolution: ResolutionKind.CLAIM,
  subjects: [{ nation: "mali", enemy: "bavaria", province: "graz" }],
};
const embargo = { ...moved, resolution: ResolutionKind.EMBARGO };
const shame = { ...moved, resolution: ResolutionKind.CONDEMNATION };

const cases: [AwayEvent, SentLine, string][] = [
  [E.WAR_DECLARED, both, "War declared on you by BAVARIA and MALI"],
  [E.WAR_NOTICE, bavaria, "Notice of war given to you by BAVARIA"],
  [E.WAR_JOINED, { subjects: [{ enemy: "mali" }] }, "You joined a war against MALI"],
  [
    E.WAR_JOINED,
    { rule: 3, subjects: [{ enemy: "mali", nation: "bavaria" }, { enemy: "venice" }] },
    "Your rule 3 joined wars against MALI at the side of BAVARIA and against VENICE",
  ],
  [
    E.CALL_WAITING,
    { subjects: [{ nation: "bavaria", enemy: "mali" }] },
    "A call to war waits for your answer: BAVARIA against MALI",
  ],
  [
    E.CALL_WAITING,
    { subjects: [{ nation: "bavaria", enemy: "mali" }, { nation: "mali" }] },
    "Calls to war wait for your answer: BAVARIA against MALI and MALI against an unknown nation",
  ],
  [
    E.CALL_MISSED,
    { subjects: [{ nation: "bavaria", enemy: "mali" }] },
    "1 call to war without an answer from you: BAVARIA against MALI",
  ],
  [E.TOWN_LOST, graz, "1 town lost: Graz (to BAVARIA)"],
  [
    E.PROVINCE_LOST,
    { times: 5, subjectCount: 5, subjects: [{ province: "graz" }, { province: "linz" }] },
    "5 provinces lost: Graz, Linz, and 3 more",
  ],
  [
    E.CAPITAL_BESIEGED,
    { ...graz, ...twoHours, going: true },
    "Your capital under siege for 2 h now: Graz (by BAVARIA)",
  ],
  [E.INSOLVENCY, twoHours, "Your nation insolvent for 2 h, but no longer"],
  [E.BANKRUPTCY, { going: true }, "Your nation bankrupt for a moment now"],
  [E.CONFERENCE_OPENED, {}, "Your enemies opened a peace conference on you"],
  [E.DEMANDS_CHANGED, {}, "The demands of the peace conference on you changed"],
  [E.CONFERENCE_LOST, {}, "The peace conference on you ended with the peace that it demanded"],
  [E.BECAME_VASSAL, bavaria, "You became the vassal of BAVARIA"],
  [E.WAS_ANNEXED, bavaria, "Your nation was annexed by BAVARIA and exists no more"],
  [
    E.LOAN_DEFAULT,
    { ...bavaria, reason: AwayReason.OWN_DEBT },
    "You are in default on loans from BAVARIA",
  ],
  [E.LOAN_DEFAULT, bavaria, "Loans from you in default: BAVARIA"],
  [
    E.TOWN_BESIEGED,
    { ...graz, ...twoHours },
    "Town under siege for 2 h, but no longer: Graz (by BAVARIA)",
  ],
  [
    E.TOWN_BESIEGED,
    { ...twoHours, going: true, subjects: [{ province: "graz" }, { province: "" }] },
    "Towns under siege for 2 h now: Graz and a place without a name",
  ],
  [E.TOWN_TAKEN, graz, "1 town taken: Graz (from BAVARIA)"],
  [E.TOWN_BACK, graz, "1 town freed: Graz (from BAVARIA)"],
  [E.TOWN_LEFT, graz, "1 town that you occupy no more: Graz (of BAVARIA)"],
  [E.PROVINCE_GAINED, graz, "1 province gained: Graz"],
  [E.MINOR_JOINED, both, "2 minor nations joined you: BAVARIA and MALI"],
  [
    E.LIQUIDATED,
    { subjects: [{ amount: 1_500_000n }] },
    "Your goods were sold to avert a bankruptcy, for 1,500 ducats",
  ],
  [E.NATION_ELIMINATED, both, "Lost the game: BAVARIA and MALI"],
  [E.MINOR_LOST, bavaria, "1 minor nation joined another nation: BAVARIA"],
  [E.PEACE_MADE, bavaria, "Peace with BAVARIA"],
  [E.TREATY_SIGNED, both, "2 treaties signed: BAVARIA and MALI"],
  [E.TREATY_SIGNED, { ...bavaria, rule: 2 }, "Your rule 2 accepted 1 treaty: BAVARIA"],
  [E.TREATY_BROKEN, bavaria, "Treaties with you broken by BAVARIA"],
  [E.TREATY_ENDED, bavaria, "1 treaty ended: BAVARIA"],
  [E.PROPOSAL_WAITING, bavaria, "A proposal waits for your answer: BAVARIA"],
  [E.PROPOSAL_WAITING, both, "Proposals wait for your answer: BAVARIA and MALI"],
  [
    E.PROPOSAL_WAITING,
    { ...bavaria, reason: AwayReason.COUNTER },
    "Another proposal instead of yours waits for your answer: BAVARIA",
  ],
  [E.PROPOSAL_MISSED, bavaria, "1 proposal lapsed without an answer from you: BAVARIA"],
  [E.PROPOSAL_DECLINED, both, "2 proposals of yours declined: BAVARIA and MALI"],
  [E.PROPOSAL_LAPSED, bavaria, "1 proposal of yours lapsed without an answer: BAVARIA"],
  [E.PROPOSAL_CLOSED, bavaria, "1 proposal of yours closed: BAVARIA"],
  [E.CONFERENCE_OPEN, bavaria, "Peace conference that you could join: on BAVARIA"],
  [
    E.CONFERENCE_OVER,
    { ...bavaria, reason: AwayReason.PEACE },
    "The peace conference on BAVARIA ended with peace for you",
  ],
  [
    E.CONFERENCE_OVER,
    { ...bavaria, reason: AwayReason.LAPSED },
    "The peace conference on BAVARIA ended without a result",
  ],
  [E.VASSAL_GAINED, bavaria, "1 vassal gained: BAVARIA"],
  [E.VASSAL_LOST, { ...bavaria, reason: AwayReason.RELEASED }, "1 vassal lost: BAVARIA"],
  [
    E.VASSAL_LOST,
    { ...bavaria, reason: AwayReason.BROKE_AWAY },
    "Vassals that broke away from you: BAVARIA",
  ],
  [
    E.VASSAL_LOST,
    { ...bavaria, reason: AwayReason.UNPROTECTED },
    "Vassals that left you, because you did not protect them: BAVARIA",
  ],
  [E.OVERLORD_LOST, bavaria, "You are no longer the vassal of BAVARIA"],
  [
    E.OVERLORD_LOST,
    { ...bavaria, reason: AwayReason.UNPROTECTED },
    "You are free of BAVARIA, who did not protect you",
  ],
  [E.NATION_ANNEXED, bavaria, "You annexed BAVARIA"],
  [
    E.UNITS_LOST,
    { times: 5, subjects: [{ province: "graz", times: 5 }] },
    "5 units lost near Graz",
  ],
  [
    E.UNITS_LOST,
    { times: 7, subjects: [{ province: "graz", times: 5 }, { times: 2 }] },
    "7 units lost near Graz (5) and a place without a name (2)",
  ],
  [E.HUNGER, { ...graz, ...twoHours, going: true }, "Hunger for 2 h now: Graz"],
  [E.UNREST, { ...graz, ...twoHours }, "High unrest for 2 h, but no longer: Graz"],
  [
    E.SUBSIDY_STOPPED,
    { ...bavaria, reason: AwayReason.OWN_DEBT },
    "Subsidies that you could not pay: BAVARIA",
  ],
  [E.SUBSIDY_STOPPED, bavaria, "Subsidies that you no longer get: BAVARIA"],
  [
    E.RULE_FAILED,
    {
      ...{ rule: 4, ruleKind: AwayRuleKind.BUY, outcome: RuleOutcome.RESERVE, ...twoHours },
      subjects: [{ thing: "grain" }],
    },
    "Your rule 4 (Buy a good: grain) failed for 2 h, but no longer: a reserve stops it",
  ],
  [
    E.RULE_FAILED,
    {
      ...{ rule: 5, ruleKind: AwayRuleKind.RECRUIT, outcome: RuleOutcome.NO_STOCK, ...twoHours },
      ...{ going: true, subjects: [{ thing: "field_guns", province: "graz" }] },
    },
    "Your rule 5 (Keep units in place: field guns, Graz) failed for 2 h now: money or goods are missing",
  ],
  [
    E.RULE_FAILED,
    { rule: 6, ruleKind: AwayRuleKind.FALL_BACK, outcome: RuleOutcome.NO_REFUGE, ...twoHours },
    "Your rule 6 (Let weak units fall back) failed for 2 h, but no longer: there is no safe town to fall back to, so the units hold",
  ],
  [E.THIRD_ANNEXED, { subjects: [{ nation: "mali", enemy: "venice" }] }, "Annexed: MALI by VENICE"],
  [
    E.TECHNOLOGY_LEARNED,
    { subjects: [{ thing: "crop_rotation" }] },
    "1 technology learned: crop rotation",
  ],
  [
    E.SURVEY_FIND,
    { subjects: [{ thing: "silk", province: "graz" }] },
    "Found by surveys: silk in Graz",
  ],
  [E.SPY_CAUGHT, graz, "1 foreign spy caught: BAVARIA in Graz"],
  [E.SPY_LOST, both, "2 spies of yours caught by BAVARIA and MALI"],
  [
    E.MISSION_DONE,
    { ...graz, times: 3, mission: SpyMission.SABOTAGE, spyOutcome: SpyOutcome.SUCCESS },
    "Spies: sabotage succeeded 3 times: Graz",
  ],
  [
    E.MISSION_DONE,
    { ...bavaria, mission: SpyMission.STEAL_TECHNOLOGY, spyOutcome: SpyOutcome.FAILURE },
    "Spies: stealing a technology failed: BAVARIA",
  ],
  [
    E.PORT_BLOCKADED,
    { ...graz, ...twoHours, going: true },
    "Port blockaded for 2 h now: Graz (by BAVARIA)",
  ],
  [
    E.PORT_BLOCKADED,
    { ...twoHours, subjects: [{ province: "graz" }, { province: "linz" }] },
    "Ports blockaded for 2 h, but no longer: Graz and Linz",
  ],
  [
    E.CARGO_LOST,
    {
      times: 2,
      subjects: [
        { thing: "silk", amount: 1_500n, nation: "bavaria" },
        { thing: "grain", amount: 2_000n },
      ],
    },
    "Cargo on its way to you captured 2 times: 1.5 silk (to BAVARIA) and 2 grain",
  ],
  [
    E.CARGO_CAPTURED,
    { subjects: [{ thing: "grain", amount: 12_000n }] },
    "Your ships captured cargo: 12 grain",
  ],
  [E.UNITS_ATTACKED, graz, "Your units were attacked near Graz"],
  [
    E.BUILDING_FINISHED,
    {
      times: 5,
      subjects: [
        { thing: "sawmill", times: 3 },
        { thing: "crop_farm", times: 2 },
      ],
    },
    "5 buildings finished: sawmill (3) and crop farm (2)",
  ],
  [
    E.UNITS_RAISED,
    { times: 4, subjects: [{ thing: "pikemen", times: 4 }] },
    "4 units recruited: pikemen (4)",
  ],
  [E.GOODS_BOUGHT, { subjects: [{ thing: "grain", amount: 12_000n }] }, "Bought: 12 grain"],
  [E.GOODS_SOLD, { subjects: [{ thing: "silk", amount: 1_500n }] }, "Sold: 1.5 silk"],
  [
    E.WORKERS_TRAINED,
    { level: WorkerLevel.ARTISAN, subjects: [{ amount: 12n }] },
    "12 artisans trained",
  ],
  [
    E.WORKERS_TRAINED,
    { level: WorkerLevel.MASTER, subjects: [{ amount: 1n }] },
    "1 master trained",
  ],
  [
    E.RULE_ACTED,
    {
      ...{ rule: 7, ruleKind: AwayRuleKind.BUILD, times: 9 },
      subjects: [{ province: "graz", times: 9 }],
    },
    "Your rule 7 (Build in a province: Graz) acted 9 times",
  ],
  [
    E.RULE_ACTED,
    { ...bavaria, rule: 8, ruleKind: AwayRuleKind.ANSWER_PROPOSALS },
    "Your rule 8 (Answer treaty proposals) acted once",
  ],
  [
    E.CONGRESS_VOTE,
    embargo,
    "The Congress waits for your vote: an embargo on MALI, brought by BAVARIA",
  ],
  [
    E.CONGRESS_VOTE,
    claimed,
    "The Congress waits for your vote: the claim of BAVARIA to Graz, against MALI",
  ],
  [E.CONGRESS_ACCUSED, embargo, "The Congress voted on an embargo on you, brought by BAVARIA"],
  [E.CONGRESS_AGAINST, claimed, "The Congress adopted the claim of BAVARIA to Graz"],
  [E.CONGRESS_AGAINST, shame, "The Congress adopted a condemnation of you, brought by BAVARIA"],
  [
    E.CONGRESS_DECIDED,
    { ...shame, reason: AwayReason.ADOPTED },
    "Vote of the Congress adopted: a condemnation of MALI, brought by BAVARIA",
  ],
  [
    E.CONGRESS_DECIDED,
    { ...embargo, reason: AwayReason.REJECTED },
    "Vote of the Congress rejected: an embargo on MALI, brought by BAVARIA",
  ],
  [
    E.CONGRESS_DECIDED,
    { ...embargo, reason: AwayReason.VOTE_LAPSED },
    "Vote of the Congress ended without a result: an embargo on MALI, brought by BAVARIA",
  ],
  [E.CONGRESS_EMBARGO_OVER, {}, "The embargo of the Congress on you ended"],
  [E.HISTORY_QUESTION, plague, "Waiting for your decision: The plague"],
  [
    E.HISTORY_HAPPENED,
    { subjects: [{ thing: "plague" }, { thing: "great_comet" }] },
    "History: The plague and great comet",
  ],
  [
    E.HISTORY_DECIDED,
    { ...plague, choice: 2, reason: AwayReason.CHOSEN },
    "You decided: The plague (Stay)",
  ],
  [
    E.HISTORY_DECIDED,
    { ...plague, choice: 1, reason: AwayReason.BY_DEFAULT },
    "Not decided in time, so this applied: The plague (Flee)",
  ],
  [E.UNSPECIFIED, {}, "Something that this page does not know. Reload the page to see it."],
];

test("says what happened", () => {
  for (const [event, sent, words] of cases) {
    expect(say(event, sent)).toBe(words);
  }
});

const events = Object.values(AwayEvent).filter((event) => typeof event === "number");

test("every event has words of its own, in a line and in the counts", () => {
  const told = new Set(cases.map(([event]) => event));
  expect(events.filter((event) => !told.has(event))).toEqual([]);
  const counts = events.map((event) => describeRest({ rest: [{ event, times: 2 }], others: 0 }));
  expect(new Set(counts).size).toBe(events.length);
});

test("sums up the rest", () => {
  const rest = [
    { event: E.BUILDING_FINISHED, times: 14 },
    { event: E.GOODS_BOUGHT, times: 1 },
  ];
  expect(describeRest({ rest, others: 0 })).toBe("And 14 buildings finished and 1 purchase.");
  expect(describeRest({ rest, others: 1 })).toBe(
    "And 14 buildings finished, 1 purchase, and 1 other event.",
  );
  expect(describeRest({ rest: [{ event: 999 as AwayEvent, times: 2 }], others: 0 })).toBe(
    "And 2 events.",
  );
  expect(describeRest({ rest: [], others: 0 })).toBe("");
});

test("says how long the player was away and when something happened", () => {
  const away = (toTick: number, lastVisitTick = 0, fromTick = lastVisitTick) =>
    describeAbsence(report({ toTick, lastVisitTick, fromTick }));
  expect(away(3_300)).toBe("The match went on for 11 min.");
  expect(away(6 * HOUR + 3_600)).toBe("The match went on for 6 h 12 min.");
  expect(away(24 * HOUR)).toBe("The match went on for 1 day.");
  expect(away(216 * HOUR, 0, 48 * HOUR)).toBe(
    "The match went on for 9 days. This is about the last 7 days.",
  );
  expect(away(76 * HOUR)).toBe("The match went on for 3 days 4 h.");
  expect(describeQuiet(report({ toTick: HOUR }))).toBe(
    "Nothing happened while you were away (1 h).",
  );
  const now = report({ toTick: 12 * HOUR });
  expect(describeAge(line(E.TOWN_LOST), now)).toBe("2 h ago");
  expect(describeAge(line(E.HUNGER, { going: true }), now)).toBe("now");
});

test("says that a caretaker looked after the nation, and for how long", () => {
  const cared = report({ toTick: 100 * HOUR, caretakerSinceTick: 72 * HOUR });
  const caretaker =
    "A caretaker looked after your nation for the last 1 day 4 h, until you came back.";
  expect(describeAbsence(cared)).toBe(`The match went on for 4 days 4 h. ${caretaker}`);
  expect(describeAbsence({ ...cared, fromTick: 52 * HOUR })).toBe(
    `The match went on for 4 days 4 h. ${caretaker} This is about the last 2 days.`,
  );
  expect(describeQuiet(cared)).toBe(
    `Nothing happened while you were away (4 days 4 h). ${caretaker}`,
  );
});

test("marks the importance without colour", () => {
  const levels = [
    AwayImportance.CRITICAL,
    AwayImportance.IMPORTANT,
    AwayImportance.NORMAL,
    AwayImportance.MINOR,
  ];
  expect(new Set(levels.map((level) => IMPORTANCE[level][0])).size).toBe(4);
});

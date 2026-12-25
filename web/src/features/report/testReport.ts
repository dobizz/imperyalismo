/** Reports for tests. */
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import {
  AwayEvent,
  AwayImportance,
  type AwayLine,
  AwayLineSchema,
  type AwayReport,
  AwayReportSchema,
  AwayRuleKind,
  RuleOutcome,
} from "../../net/gen/imperyalismo/v1/server_pb";

export type SentLine = Exclude<MessageInitShape<typeof AwayLineSchema>, { $typeName: string }>;
type SentReport = Exclude<MessageInitShape<typeof AwayReportSchema>, { $typeName: string }>;

export const HOUR = 18_000;

/** A line about each subject once, unless it says something else. */
export function line(event: AwayEvent, sent: SentLine = {}): AwayLine {
  const { subjects = [] } = sent;
  return create(AwayLineSchema, {
    ...{ event, importance: AwayImportance.IMPORTANT, times: Math.max(1, subjects.length) },
    ...{ subjectCount: subjects.length, lastTick: 10 * HOUR, ...sent },
  });
}

export const report = (sent: SentReport = {}): AwayReport =>
  create(AwayReportSchema, { toTick: 12 * HOUR, ...sent });

const { CRITICAL, IMPORTANT, NORMAL, MINOR } = AwayImportance;

/** The report of 500 events: 12 lines, all of them long, and as many counts as there can be. */
export function fullReport(): AwayReport {
  const three = (...provinces: string[]) =>
    provinces.map((province) => ({ province, nation: "bavaria", times: 7 }));
  const rule = (n: number, sent: SentLine) =>
    line(AwayEvent.RULE_FAILED, {
      ...{ importance: IMPORTANT, rule: n, going: true, lastedTicks: 7 * HOUR, times: 3 },
      ...sent,
    });
  return report({
    lastVisitTick: 0,
    lines: [
      line(AwayEvent.CAPITAL_BESIEGED, {
        ...{ importance: CRITICAL, going: true, lastedTicks: 5 * HOUR },
        subjects: [{ province: "vienna", nation: "bavaria" }],
      }),
      line(AwayEvent.PROVINCE_LOST, {
        ...{ importance: CRITICAL, times: 9, subjectCount: 9 },
        subjects: three("graz", "linz", "brno"),
      }),
      line(AwayEvent.CALL_WAITING, {
        ...{ importance: CRITICAL, going: true },
        subjects: [
          { nation: "bavaria", enemy: "ottoman_empire" },
          { nation: "venice", enemy: "ottoman_empire" },
        ],
      }),
      line(AwayEvent.WAR_DECLARED, { importance: CRITICAL, subjects: [{ nation: "bavaria" }] }),
      line(AwayEvent.LOAN_DEFAULT, { importance: CRITICAL, subjects: [{ nation: "venice" }] }),
      line(AwayEvent.PROPOSAL_WAITING, {
        ...{ importance: IMPORTANT, going: true },
        subjects: [{ nation: "venice" }, { nation: "ottoman_empire" }],
      }),
      rule(4, {
        ...{ ruleKind: AwayRuleKind.BUY, outcome: RuleOutcome.IN_DEBT },
        subjects: [{ thing: "grain" }],
      }),
      rule(5, {
        ...{ ruleKind: AwayRuleKind.RECRUIT, outcome: RuleOutcome.NO_UNIT },
        subjects: [{ thing: "archers", province: "graz" }],
      }),
      rule(6, {
        ...{ ruleKind: AwayRuleKind.BUILD, outcome: RuleOutcome.NO_SITE },
        subjects: [{ province: "vienna" }],
      }),
      line(AwayEvent.UNITS_LOST, {
        ...{ importance: IMPORTANT, times: 120, subjectCount: 6 },
        subjects: three("graz", "linz", "brno").map((s) => ({ ...s, times: 30, hex: 3601 })),
      }),
      line(AwayEvent.TECHNOLOGY_LEARNED, {
        ...{ importance: NORMAL, times: 4, subjectCount: 4 },
        subjects: [{ thing: "crop_rotation" }, { thing: "printing_press" }, { thing: "banking" }],
      }),
      line(AwayEvent.GOODS_BOUGHT, {
        ...{ importance: MINOR, times: 40, subjectCount: 5 },
        subjects: ["grain", "lumber", "paper"].map((thing) => ({ thing, amount: 1_250_000n })),
      }),
    ],
    rest: [
      { event: AwayEvent.UNREST, times: 6 },
      { event: AwayEvent.HUNGER, times: 9 },
      { event: AwayEvent.UNITS_ATTACKED, times: 180 },
      { event: AwayEvent.MISSION_DONE, times: 12 },
      { event: AwayEvent.BUILDING_FINISHED, times: 14 },
      { event: AwayEvent.UNITS_RAISED, times: 33 },
      { event: AwayEvent.GOODS_SOLD, times: 40 },
      { event: AwayEvent.RULE_ACTED, times: 61 },
    ],
    others: 17,
  });
}

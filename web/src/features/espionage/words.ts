/** Says in plain words what spies do and what became of them. */
import {
  type Spy,
  SpyMission,
  SpyOutcome,
  type SpyReport,
} from "../../net/gen/imperyalismo/v1/server_pb";
import type { Catalogue } from "../economy/catalogue";
import { formatMinutes, TICKS_PER_MINUTE } from "../technology/time";

export interface Names {
  catalogue: Catalogue;
  nationName: (key: string) => string;
}

export const MISSIONS = [
  [SpyMission.SCOUT, "Scout a province"],
  [SpyMission.STEAL_TECHNOLOGY, "Steal a technology"],
  [SpyMission.SABOTAGE, "Sabotage a building"],
  [SpyMission.COUNTER_SPY, "Counter-spy at home"],
] as const;

const KINDS: Partial<Record<SpyMission, string>> = {
  [SpyMission.SCOUT]: "scouting",
  [SpyMission.STEAL_TECHNOLOGY]: "stealing a technology",
  [SpyMission.SABOTAGE]: "sabotage",
};

/** What the mission does, and what it may not do. */
export function explainMission(mission: SpyMission): string {
  switch (mission) {
    case SpyMission.SCOUT:
      return "A success shows the province for a while.";
    case SpyMission.STEAL_TECHNOLOGY:
      return "A success adds part of the work on the technology. It may still find nothing: the other nation may not know it.";
    case SpyMission.SABOTAGE:
      return "A success stops one building in the province for a while. It may still find nothing: the province may have changed hands or have nothing to stop.";
    case SpyMission.COUNTER_SPY:
      return "A counter-spy costs nothing and stays until you recall it. Spies of others are caught more often.";
    default:
      return "";
  }
}

/** Minutes from now to a tick, rounded up as the server counts whole minutes. */
const until = (tick: number, minute: number) => Math.ceil(tick / TICKS_PER_MINUTE) - minute;

/** What the spy is doing. `minute` is that of the match now. */
export function describeDuty(spy: Spy, minute: number, { catalogue, nationName }: Names): string {
  const province = catalogue.province(spy.province);
  const nation = nationName(spy.nation);
  const left = until(spy.endTick, minute);
  const ends = left <= 1 ? "ends within a minute" : `${formatMinutes(left)} left`;
  switch (spy.mission) {
    case SpyMission.UNSPECIFIED:
      return "Idle";
    case SpyMission.COUNTER_SPY:
      return "On duty at home as a counter-spy, without end";
    case SpyMission.SCOUT:
      return `Scouting ${province} (${nation}), ${ends}`;
    case SpyMission.STEAL_TECHNOLOGY:
      return `Stealing ${catalogue.knowledge.tech(spy.technology)} from ${nation}, ${ends}`;
    case SpyMission.SABOTAGE:
      return `Sabotaging in ${province} (${nation}), ${ends}`;
    default:
      return "Busy";
  }
}

/** What happened, without the fate of the spy. */
function describeEvent(
  report: SpyReport,
  minute: number,
  { catalogue, nationName }: Names,
): string {
  const nation = nationName(report.nation);
  if (report.outcome === SpyOutcome.CAUGHT) {
    const kind = KINDS[report.mission];
    return `You caught a spy of ${nation}${kind ? `, sent for ${kind}` : ""}.`;
  }
  const who = `Spy ${report.spy}`;
  const province = `${catalogue.province(report.province)} (${nation})`;
  const technology = `${catalogue.knowledge.tech(report.technology)} from ${nation}`;
  const aim =
    report.mission === SpyMission.SCOUT
      ? `scout ${province}`
      : report.mission === SpyMission.STEAL_TECHNOLOGY
        ? `steal ${technology}`
        : report.mission === SpyMission.SABOTAGE
          ? `sabotage a building in ${province}`
          : `carry out a mission against ${nation}`;
  switch (report.outcome) {
    case SpyOutcome.SUCCESS: {
      if (report.mission === SpyMission.SCOUT) {
        const left = until(report.untilTick, minute);
        const sight =
          left > 0 ? `It stays in sight for ${formatMinutes(left)}.` : "It is out of sight again.";
        return `${who} scouted ${province}. ${sight}`;
      }
      if (report.mission === SpyMission.STEAL_TECHNOLOGY) {
        return `${who} stole part of the work on ${technology}.`;
      }
      if (report.mission === SpyMission.SABOTAGE) {
        return `${who} stopped a building in ${province}.`;
      }
      return `${who} succeeded: it was to ${aim}.`;
    }
    case SpyOutcome.FAILURE:
      return `${who} failed to ${aim}.`;
    case SpyOutcome.FOUND_NOTHING:
      return `${who} set out to ${aim}, and found nothing to do it with.`;
    default:
      return `The mission of spy ${report.spy} has ended. It was to ${aim}.`;
  }
}

export function describeReport(report: SpyReport, minute: number, names: Names): string {
  const event = describeEvent(report, minute, names);
  return report.captured ? `${event} The spy was caught and is lost.` : event;
}

export function describeAge(tick: number, minute: number): string {
  const age = minute - Math.floor(tick / TICKS_PER_MINUTE);
  return age < 1 ? "Just now" : `${formatMinutes(age)} ago`;
}

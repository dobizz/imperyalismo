/** Says in plain words what spies do and what became of them. */

import { formatFacts, t } from "../../i18n";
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
  [SpyMission.SCOUT, t("espionage.scoutAProvince")],
  [SpyMission.STEAL_TECHNOLOGY, t("espionage.stealATechnology")],
  [SpyMission.SABOTAGE, t("espionage.sabotageABuilding")],
  [SpyMission.COUNTER_SPY, t("espionage.counterSpyAtHome")],
] as const;

const KINDS: Partial<Record<SpyMission, string>> = {
  [SpyMission.SCOUT]: t("espionage.scoutingKind"),
  [SpyMission.STEAL_TECHNOLOGY]: t("espionage.stealingATechnology"),
  [SpyMission.SABOTAGE]: t("espionage.sabotage"),
};

/** What the mission does, and what it may not do. */
export function explainMission(mission: SpyMission): string {
  switch (mission) {
    case SpyMission.SCOUT:
      return t("espionage.aSuccessShowsTheProvinceFor");
    case SpyMission.STEAL_TECHNOLOGY:
      return t("espionage.aSuccessAddsPartOfThe");
    case SpyMission.SABOTAGE:
      return t("espionage.aSuccessStopsOneBuildingIn");
    case SpyMission.COUNTER_SPY:
      return t("espionage.aCounterSpyCostsNothingAnd");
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
  const ends =
    left <= 1
      ? t("espionage.endsWithinAMinute")
      : t("espionage.left", { time: formatMinutes(left) });
  switch (spy.mission) {
    case SpyMission.UNSPECIFIED:
      return t("espionage.idle");
    case SpyMission.COUNTER_SPY:
      return t("espionage.onDutyAtHomeAsA");
    case SpyMission.SCOUT:
      return t("espionage.scouting", { province, nation, ends });
    case SpyMission.STEAL_TECHNOLOGY:
      return t("espionage.stealingFrom", {
        technology: catalogue.knowledge.tech(spy.technology),
        nation,
        ends,
      });
    case SpyMission.SABOTAGE:
      return t("espionage.sabotagingIn", { province, nation, ends });
    default:
      return t("espionage.busy");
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
    return kind
      ? t("espionage.youCaughtASpySentFor", { nation, kind })
      : t("espionage.youCaughtASpyOf", { nation });
  }
  const { spy } = report;
  const province = t("espionage.provinceOf", {
    province: catalogue.province(report.province),
    nation,
  });
  const technology = t("espionage.from", {
    technology: catalogue.knowledge.tech(report.technology),
    nation,
  });
  const aim =
    report.mission === SpyMission.SCOUT
      ? t("espionage.scout", { province })
      : report.mission === SpyMission.STEAL_TECHNOLOGY
        ? t("espionage.steal", { technology })
        : report.mission === SpyMission.SABOTAGE
          ? t("espionage.sabotageABuildingIn", { province })
          : t("espionage.carryOutAMissionAgainst", { nation });
  switch (report.outcome) {
    case SpyOutcome.SUCCESS: {
      if (report.mission === SpyMission.SCOUT) {
        const left = until(report.untilTick, minute);
        return left > 0
          ? t("espionage.scoutedAndSees", { spy, province, time: formatMinutes(left) })
          : t("espionage.scouted", { spy, province });
      }
      if (report.mission === SpyMission.STEAL_TECHNOLOGY) {
        return t("espionage.stolePartOfTheWorkOn", { spy, technology });
      }
      if (report.mission === SpyMission.SABOTAGE) {
        return t("espionage.stoppedABuildingIn", { spy, province });
      }
      return t("espionage.succeededItWasTo", { spy, aim });
    }
    case SpyOutcome.FAILURE:
      return t("espionage.failedTo", { spy, aim });
    case SpyOutcome.FOUND_NOTHING:
      return t("espionage.setOutToAndFoundNothing", { spy, aim });
    default:
      return t("espionage.theMissionOfSpyHasEnded", { spy, aim });
  }
}

export function describeReport(report: SpyReport, minute: number, names: Names): string {
  const event = describeEvent(report, minute, names);
  return report.captured ? formatFacts([event, t("espionage.theSpyWasCaughtAndIs")], " ") : event;
}

export function describeAge(tick: number, minute: number): string {
  const age = minute - Math.floor(tick / TICKS_PER_MINUTE);
  return age < 1 ? t("espionage.justNow") : t("espionage.ago", { time: formatMinutes(age) });
}

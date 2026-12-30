/** Where a click on a line of the report leads. */

import { t } from "../../i18n";
import { AwayEvent, type AwayLine } from "../../net/gen/imperyalismo/v1/server_pb";

/** A hex to look at, or the name of a panel to open. */
export type Target =
  { readonly hex: number; readonly panel?: undefined } | { readonly panel: string };

const PANELS: ReadonlyMap<AwayEvent, string> = new Map([
  ...[
    AwayEvent.INSOLVENCY,
    AwayEvent.BANKRUPTCY,
    AwayEvent.LIQUIDATED,
    AwayEvent.WORKERS_TRAINED,
    AwayEvent.BUILDING_FINISHED,
  ].map((event) => [event, t("report.economy")] as const),
  ...[
    AwayEvent.GOODS_BOUGHT,
    AwayEvent.GOODS_SOLD,
    AwayEvent.CARGO_LOST,
    AwayEvent.CARGO_CAPTURED,
  ].map((event) => [event, t("report.market")] as const),
  ...[AwayEvent.RULE_FAILED, AwayEvent.RULE_ACTED].map(
    (event) => [event, t("report.standingOrders")] as const,
  ),
  ...[
    AwayEvent.TECHNOLOGY_LEARNED,
    AwayEvent.SPY_CAUGHT,
    AwayEvent.SPY_LOST,
    AwayEvent.MISSION_DONE,
  ].map((event) => [event, t("report.knowledge")] as const),
  ...[
    AwayEvent.CONFERENCE_OPENED,
    AwayEvent.DEMANDS_CHANGED,
    AwayEvent.CONFERENCE_LOST,
    AwayEvent.CONGRESS_VOTE,
    AwayEvent.CONGRESS_ACCUSED,
    AwayEvent.CONGRESS_AGAINST,
    AwayEvent.CONGRESS_DECIDED,
    AwayEvent.CONGRESS_EMBARGO_OVER,
  ].map((event) => [event, t("report.diplomacy")] as const),
  ...[AwayEvent.HISTORY_QUESTION, AwayEvent.HISTORY_HAPPENED, AwayEvent.HISTORY_DECIDED].map(
    (event) => [event, t("report.history")] as const,
  ),
]);

/**
 * The place of the newest subject that has one, or else the panel that the line is about. `towns` are the hexes of
 * the towns that the player knows, by province. There may be neither.
 */
export function targetOf(line: AwayLine, towns: ReadonlyMap<string, number>): Target | undefined {
  const panel = PANELS.get(line.event);
  if (panel) {
    return { panel };
  }
  for (const { hex, province } of line.subjects) {
    const at = hex > 0 ? hex - 1 : towns.get(province);
    if (at !== undefined) {
      return { hex: at };
    }
  }
  return line.subjects.some(({ nation }) => nation) ? { panel: t("report.diplomacy") } : undefined;
}

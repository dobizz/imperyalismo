/** The sieges, occupations and blockades that the player's nation has a part in, for the map, the bar and the panel. */
import type { SiegeMark } from "../../game/bridge";
import { t } from "../../i18n";
import type { View } from "../../net/view";
import { townsOf } from "../governance/model";
import { formatTicks } from "../technology/time";

export interface Campaign {
  readonly key: string;
  readonly province: string;
  /** The hex of the town, if the player knows it. */
  readonly hex: number | undefined;
  /** The besieger or blockader, or the other nation of an occupation. */
  readonly nation: string;
  readonly own: boolean;
  /** Of a siege only: from 0 to 1. */
  readonly done?: number;
  /** An occupation runs on, and so does a blockade. A siege rises, holds or fades. */
  readonly trend: "occupied" | "blockaded" | "rises" | "holds" | "fades";
  /** The ticks until the town falls at this pace or the province changes hands. Missing if neither is near. */
  readonly ticks?: number;
}

/** Whether there are any, which is quicker to say. */
export const hasCampaigns = ({ sieges, occupations, blockades }: View) =>
  sieges.size + occupations.size + blockades.length > 0;

export function campaignsOf(view: View): Campaign[] {
  if (!hasCampaigns(view)) {
    return [];
  }
  const towns = townsOf(view);
  const sieges = [...view.sieges].map(([key, siege]): Campaign => {
    const { province, besieger, progress, needed, pace, fading } = siege;
    return {
      ...{ key, province, hex: towns.get(province), nation: besieger },
      own: besieger === view.nation,
      done: Math.min(1, progress / needed),
      ...(pace > 0
        ? { trend: "rises", ticks: Math.ceil(((needed - progress) * 100) / pace) }
        : { trend: fading ? "fades" : "holds" }),
    };
  });
  const occupations = [...view.occupations.values()].map(
    ({ province, nation, occupying, transferTick }): Campaign => ({
      ...{ key: `occupied ${province}`, province, hex: towns.get(province), nation },
      own: occupying,
      trend: "occupied",
      ticks: Math.max(0, transferTick - view.tick),
    }),
  );
  const blockades = view.blockades.map(
    ({ province, blockader }): Campaign => ({
      ...{
        key: `blockaded ${province} ${blockader}`,
        province,
        hex: towns.get(province),
      },
      ...{ nation: blockader, own: blockader === view.nation, trend: "blockaded" },
    }),
  );
  return [...sieges, ...occupations, ...blockades];
}

const percent = (done = 0) => t("economy.percent", { share: Math.floor(100 * done) });

/** What is going on, in one sentence. */
export function describeCampaign(
  { own, nation, province, trend }: Campaign,
  names: { nation: (key: string) => string; province: (key: string) => string },
): string {
  const place = names.province(province);
  if (trend === "occupied") {
    return own
      ? t("military.youOccupy", { place })
      : t("military.occupies", { nation: names.nation(nation), place });
  }
  if (trend === "blockaded") {
    return own
      ? t("military.youBlockadeTheHarbourOf", { place })
      : t("military.blockadesThePortOf2", { nation: names.nation(nation), place });
  }
  return own
    ? t("military.youBesiege", { place })
    : t("military.besieges2", { nation: names.nation(nation), place });
}

/** How it stands and what comes of it when. */
export function describeTrend({ own, trend, done, ticks = 0 }: Campaign): string {
  switch (trend) {
    case "occupied":
      return own
        ? t("military.theProvinceBecomesYoursIn", { time: formatTicks(ticks) })
        : t("military.youLoseTheProvinceIn", { time: formatTicks(ticks) });
    case "blockaded":
      return own
        ? t("military.ifThereIsAPortNothing")
        : t("military.nothingPassesThroughThePortNo");
    case "rises":
      return t("military.doneTheTownFallsInIf", { done: percent(done), time: formatTicks(ticks) });
    case "holds":
      return t("military.doneTheSiegeStandsStill", { done: percent(done) });
    case "fades":
      return t("military.doneTheSiegeFades", { done: percent(done) });
  }
}

/** What the map shows at the towns that the player knows. A blockade gives way to anything else at the same town. */
export function marksOf(campaigns: readonly Campaign[]): SiegeMark[] {
  return campaigns.flatMap(({ hex, own, done, trend, ticks = 0 }, i) =>
    hex === undefined ||
    (trend === "blockaded" && campaigns.findIndex((one) => one.hex === hex) < i)
      ? []
      : [
          {
            ...{ hex, own },
            ...(done !== undefined && { done }),
            text:
              trend === "blockaded"
                ? t("military.blockade")
                : trend === "rises" || trend === "occupied"
                  ? formatTicks(ticks)
                  : t(trend === "holds" ? "military.markHolds" : "military.markFades", {
                      done: percent(done),
                    }),
          },
        ],
  );
}

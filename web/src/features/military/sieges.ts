/** The sieges and occupations that the player's nation has a part in, for the map, the bar and the panel. */
import type { SiegeMark } from "../../game/bridge";
import type { View } from "../../net/view";
import { townsOf } from "../governance/model";
import { formatTicks } from "../technology/time";

export interface Campaign {
  readonly key: string;
  readonly province: string;
  /** The hex of the town, if the player knows it. */
  readonly hex: number | undefined;
  /** The besieger, or the other nation of an occupation. */
  readonly nation: string;
  readonly own: boolean;
  /** Of a siege only: from 0 to 1. */
  readonly done?: number;
  /** An occupation runs on. A siege rises, holds or fades. */
  readonly trend: "occupied" | "rises" | "holds" | "fades";
  /** The ticks until the town falls at this pace or the province changes hands. Missing if neither is near. */
  readonly ticks?: number;
}

export function campaignsOf(view: View): Campaign[] {
  if (view.sieges.size + view.occupations.size === 0) {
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
  return [...sieges, ...occupations];
}

const percent = (done = 0) => `${Math.floor(100 * done)}%`;

/** What is going on, in one sentence. */
export function describeCampaign(
  { own, nation, province, trend }: Campaign,
  names: { nation: (key: string) => string; province: (key: string) => string },
): string {
  const place = names.province(province);
  if (trend === "occupied") {
    return own ? `You occupy ${place}.` : `${names.nation(nation)} occupies ${place}.`;
  }
  return own ? `You besiege ${place}.` : `${names.nation(nation)} besieges ${place}.`;
}

/** How it stands and what comes of it when. */
export function describeTrend({ own, trend, done, ticks = 0 }: Campaign): string {
  switch (trend) {
    case "occupied":
      return own
        ? `The province becomes yours in ${formatTicks(ticks)}.`
        : `You lose the province in ${formatTicks(ticks)}.`;
    case "rises":
      return `${percent(done)} done. The town falls in ${formatTicks(ticks)} if nothing changes.`;
    case "holds":
      return `${percent(done)} done. The siege stands still.`;
    case "fades":
      return `${percent(done)} done. The siege fades.`;
  }
}

/** What the map shows at the towns that the player knows. */
export function marksOf(campaigns: readonly Campaign[]): SiegeMark[] {
  return campaigns.flatMap(({ hex, own, done, trend, ticks = 0 }) =>
    hex === undefined
      ? []
      : [
          {
            ...{ hex, own },
            ...(done !== undefined && { done }),
            text:
              trend === "rises" || trend === "occupied"
                ? formatTicks(ticks)
                : `${percent(done)} ${trend}`,
          },
        ],
  );
}

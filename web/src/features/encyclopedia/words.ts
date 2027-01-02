/** The words of the encyclopedia. What it says about history comes from the server alone. */

import { t } from "../../i18n";
import { yearText } from "../technology/time";
import type { Kind } from "./names";

export const TITLE = t("encyclopedia.encyclopedia");

export const KIND_NAMES: Readonly<Record<Kind, { one: string; many: string }>> = {
  good: { one: t("encyclopedia.good"), many: t("encyclopedia.goods") },
  nation: { one: t("encyclopedia.nation"), many: t("encyclopedia.nations") },
  technology: { one: t("encyclopedia.technology"), many: t("encyclopedia.technologies") },
  event: { one: t("encyclopedia.historicalEvent"), many: t("encyclopedia.historicalEvents") },
  topic: { one: t("encyclopedia.topic"), many: t("encyclopedia.topics") },
};

const TIERS: Partial<Record<string, string>> = {
  food: t("encyclopedia.food"),
  raw: t("encyclopedia.rawMaterial"),
  regional: t("encyclopedia.regionalGood"),
  precious: t("encyclopedia.preciousGood"),
  material: t("encyclopedia.material"),
  finished: t("encyclopedia.finishedGood"),
};

export const describeTier = (tier: string) => TIERS[tier] ?? t("encyclopedia.good");

export function describeDeposit(deposit: string): string {
  switch (deposit) {
    case "":
      return t("encyclopedia.noneNeeded");
    case "visible":
      return t("encyclopedia.onlyFromADepositWhichEverybody");
    case "hidden":
      return t("encyclopedia.onlyFromADepositWhichA");
    default:
      return t("encyclopedia.onlyFromADeposit");
  }
}

export function describeStart(start: string, tier: string): string {
  switch (start) {
    case "staple":
      return tier === "food"
        ? t("encyclopedia.everyNationCanExtractItOr")
        : t("encyclopedia.everyNationCanExtractItFrom");
    case "speciality":
      return t("encyclopedia.oneOfTheSpecialitiesOfWhich");
    default:
      return "";
  }
}

const LEANINGS: Partial<Record<string, string>> = {
  caution: t("encyclopedia.caution"),
  diplomacy: t("encyclopedia.diplomacy"),
  expansion: t("encyclopedia.expansion"),
  learning: t("encyclopedia.learning"),
  trade: t("encyclopedia.trade"),
};

export const describeLeaning = (kind: string) => LEANINGS[kind] ?? t("encyclopedia.somethingElse");

/** Writes the key of a culture as a name: "han_chinese" is "Han Chinese". */
export const describeCulture = (key: string) =>
  key
    .split("_")
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");

/** "1500", "300 BC" or "about 1445". */
export function formatYear(year: number, circa = false): string {
  const words = yearText(year);
  return circa ? t("encyclopedia.about3", { words }) : words;
}

export function describeWindow(from: number, to: number, circa: boolean): string {
  return from === to
    ? formatYear(from, circa)
    : t("encyclopedia.to", { from: formatYear(from, circa), to: formatYear(to) });
}

export function describeTimes(times: number, years: number): string {
  if (times <= 1) {
    return t("encyclopedia.onceAtMost");
  }
  return years > 0
    ? t("encyclopedia.upToTimesApart", { times, years })
    : t("encyclopedia.upToTimes", { times });
}

/** Said to a screen reader too after each change of the search. */
export function describeResults(query: string, count: number): string {
  if (count === 0) {
    return t("encyclopedia.nothingFoundFor", { query });
  }
  return t("encyclopedia.pagesFound", { count });
}

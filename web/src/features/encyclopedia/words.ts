/** The words of the encyclopedia. What it says about history comes from the server alone. */
import type { Kind } from "./names";

export const TITLE = "Encyclopedia";

export const KIND_NAMES: Readonly<Record<Kind, { one: string; many: string }>> = {
  good: { one: "Good", many: "Goods" },
  nation: { one: "Nation", many: "Nations" },
  technology: { one: "Technology", many: "Technologies" },
  event: { one: "Historical event", many: "Historical events" },
};

const TIERS: Partial<Record<string, string>> = {
  food: "Food",
  raw: "Raw material",
  regional: "Regional good",
  precious: "Precious good",
  material: "Material",
  finished: "Finished good",
};

export const describeTier = (tier: string) => TIERS[tier] ?? "Good";

export function describeDeposit(deposit: string): string {
  switch (deposit) {
    case "":
      return "None needed";
    case "visible":
      return "Only from a deposit, which everybody who sees the land can see";
    case "hidden":
      return "Only from a deposit, which a survey has to find";
    default:
      return "Only from a deposit";
  }
}

export function describeStart(start: string, tier: string): string {
  switch (start) {
    case "staple":
      return tier === "food"
        ? "Every nation can extract it, or another food, from the start."
        : "Every nation can extract it from the start.";
    case "speciality":
      return "One of the specialities, of which every nation starts with at least one within reach.";
    default:
      return "";
  }
}

const LEANINGS: Partial<Record<string, string>> = {
  caution: "Caution",
  diplomacy: "Diplomacy",
  expansion: "Expansion",
  learning: "Learning",
  trade: "Trade",
};

export const describeLeaning = (kind: string) => LEANINGS[kind] ?? "Something else";

/** Writes the key of a culture as a name: "han_chinese" is "Han Chinese". */
export const describeCulture = (key: string) =>
  key
    .split("_")
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");

/** "1500", "300 BC" or "about 1445". */
export function formatYear(year: number, circa = false): string {
  const words = year < 0 ? `${-year} BC` : String(year);
  return circa ? `about ${words}` : words;
}

export function describeWindow(from: number, to: number, circa: boolean): string {
  return from === to ? formatYear(from, circa) : `${formatYear(from, circa)} to ${formatYear(to)}`;
}

export function describeTimes(times: number, years: number): string {
  if (times <= 1) {
    return "Once at most";
  }
  return `Up to ${times} times${years > 0 ? `, at least ${years} years apart` : ""}`;
}

/** Said to a screen reader too after each change of the search. */
export function describeResults(query: string, count: number): string {
  if (count === 0) {
    return `Nothing found for “${query}”.`;
  }
  return count === 1 ? "1 page found." : `${count} pages found.`;
}

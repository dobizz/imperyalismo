import { compareTexts } from "../../i18n";
/** Puts the technologies in the order of the tree, and says how each one stands. */
import type { Technology } from "../../net/view";
import type { TechInfo } from "./catalogue";

/** Every technology after its prerequisites, and otherwise by year and name. */
export function inTreeOrder(techs: ReadonlyMap<string, TechInfo>): TechInfo[] {
  const waiting = [...techs.values()].sort(
    (a, b) => a.year - b.year || compareTexts(a.name, b.name),
  );
  const ordered: TechInfo[] = [];
  const placed = new Set<string>();
  const place = (tech: TechInfo) => {
    if (placed.has(tech.key)) {
      return;
    }
    placed.add(tech.key);
    for (const need of tech.needs) {
      const first = techs.get(need);
      if (first) {
        place(first);
      }
    }
    ordered.push(tech);
  };
  waiting.forEach(place);
  return ordered;
}

export type Standing =
  | { readonly state: "known" }
  /** In the queue, at this place. */
  | { readonly state: "queued"; readonly place: number }
  | { readonly state: "early" }
  | { readonly state: "locked"; readonly missing: readonly string[] }
  | { readonly state: "open" }
  /** The year of the match is not known yet. */
  | { readonly state: "unsure" };

export function standing(
  { key, year, needs }: TechInfo,
  { known, queue }: Technology,
  now: number | undefined,
): Standing {
  if (known.has(key)) {
    return { state: "known" };
  }
  const place = queue.findIndex((entry) => entry.technology === key);
  if (place >= 0) {
    return { state: "queued", place };
  }
  if (now !== undefined && now < year) {
    return { state: "early" };
  }
  const missing = needs.filter((need) => !known.has(need));
  if (missing.length) {
    return { state: "locked", missing };
  }
  return { state: now === undefined ? "unsure" : "open" };
}

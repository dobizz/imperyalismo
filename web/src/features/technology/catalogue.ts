/** The static technology data of `GET /api/catalogue`, for display. */
import type { SentUnitType } from "../military/catalogue";

export interface SentEffect {
  kind: string;
  unit?: string;
  building?: string;
  number?: string;
  good?: string;
  class?: string;
  stat?: string;
  percent?: number;
}

export interface TechInfo {
  readonly key: string;
  readonly name: string;
  readonly branch: string;
  /** The first year in which anyone can know it. */
  readonly year: number;
  /** The keys of its prerequisites. */
  readonly needs: readonly string[];
  readonly effects: readonly Readonly<SentEffect>[];
  readonly points: number;
}

export interface SentKnowledge {
  units?: SentUnitType[];
  techs?: {
    key: string;
    name: string;
    branch: string;
    year: number;
    needs: string[];
    effects: SentEffect[];
    points: number;
  }[];
  calendar?: { first_year: number; year_ticks: Record<string, number> };
}

export interface Knowledge {
  /** All technologies by key, or none until the data has loaded. */
  readonly techs: ReadonlyMap<string, TechInfo>;
  readonly tech: (key: string) => string;
  readonly unit: (key: string) => string;
  /**
   * The game year at a tick of a match that lasts some days, or null for one without an end.
   * Undefined if it is not known.
   */
  readonly year: (tick: number, days: number | null) => number | undefined;
}

export function newKnowledge(sent?: SentKnowledge): Knowledge {
  const techs = new Map(sent?.techs?.map((tech) => [tech.key, tech]));
  const units = new Map(sent?.units?.map(({ key, name }) => [key, name]));
  const calendar = sent?.calendar;
  const readable = (key: string) => key.replaceAll("_", " ");
  return {
    techs,
    tech: (key) => techs.get(key)?.name ?? readable(key),
    unit: (key) => units.get(key) ?? readable(key),
    year(tick, days) {
      const length = calendar?.year_ticks[String(days ?? 0)];
      return calendar && length ? calendar.first_year + Math.floor(tick / length) : undefined;
    },
  };
}
